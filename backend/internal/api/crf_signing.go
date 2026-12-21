package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	db "github.com/aces/backend/internal/db/sql"
	"github.com/aces/backend/internal/tenant"
	"github.com/aces/backend/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pdfcpu/pdfcpu/pkg/api"
)

// ─── CRF signing ───
// The admin uploads each authorized signer's signature image; the student
// then uploads their own course registration form PDF, drags/aligns each
// signature onto it (the signing area differs per form version/year), checks
// the stamped preview, and approves. The server only stamps after approval,
// using the placements the student saved.

var crfSignatureKinds = map[string]bool{"hod": true, "exam_officer": true}

var signatureImageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true}

// uploadCRFSignatureAsset POST /crf-signatures/:kind — hod/admin/delegated_admin.
// multipart/form-data: file (PNG/JPEG, background auto-removed).
// signAssetLinks and signSubmissionLinks replace stored file paths with signed
// links for one response. They are called on rows that are only about to be
// serialised, so the database keeps the storage-relative form.
func (server *Server) signAssetLinks(asset *db.CRFSignatureAsset) {
	asset.FilePath = server.uploads.SignStored(asset.FilePath)
}

func (server *Server) signSubmissionLinks(sub *db.CRFSigningSubmission) {
	sub.OriginalFilePath = server.uploads.SignStored(sub.OriginalFilePath)
	sub.SignedFilePath = server.uploads.SignStored(sub.SignedFilePath)
}

// canManageCRFSignatureKind reports whether the caller is allowed to upload or
// delete the given CRF signature asset kind. HOD and granted delegated admins
// can manage any kind; an exam_officer can only manage the "exam_officer" kind.
func canManageCRFSignatureKind(ctx *gin.Context, kind string) bool {
	if staffAccess(ctx, capManageCourseForms, "hod", "delegated_admin", "admin") {
		return true
	}
	return kind == "exam_officer" && staffAccess(ctx, capManageCourseForms, "exam_officer")
}

func canAccessCRFSubmissionStaff(ctx *gin.Context) bool {
	return isStaffRole(ctx, capManageCourseForms) || staffAccess(ctx, capManageCourseForms, "exam_officer")
}

func (server *Server) uploadCRFSignatureAsset(ctx *gin.Context) {
	kind := ctx.Param("kind")
	if !crfSignatureKinds[kind] {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid signature kind"})
		return
	}
	if !canManageCRFSignatureKind(ctx, kind) {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "exam officer can only manage the exam officer signature"})
		return
	}

	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	file, header, err := ctx.Request.FormFile("file")
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "a signature image is required"})
		return
	}
	defer file.Close()

	if !signatureImageExts[strings.ToLower(filepath.Ext(header.Filename))] {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "signature must be a PNG or JPEG image"})
		return
	}

	rawBytes, err := io.ReadAll(file)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	// Strip the paper background, keeping the ink — see ExtractSignature.
	extracted, err := utils.ExtractSignature(rawBytes)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "could not process this image — is it a valid PNG or JPEG?"})
		return
	}

	savedPath, err := server.storage.SaveBytes(extracted, "crf-signatures", ".png")
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	asset, err := queries.UpsertCRFSignatureAsset(ctx, db.UpsertCRFSignatureAssetParams{
		Kind:       kind,
		FilePath:   savedPath,
		UploadedBy: getUserID(ctx),
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	server.signAssetLinks(&asset)
	ctx.JSON(http.StatusOK, asset)
}

// deleteCRFSignatureAsset DELETE /crf-signatures/:kind — hod/admin/delegated_admin/exam_officer.
func (server *Server) deleteCRFSignatureAsset(ctx *gin.Context) {
	kind := ctx.Param("kind")
	if !crfSignatureKinds[kind] {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid signature kind"})
		return
	}
	if !canManageCRFSignatureKind(ctx, kind) {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "exam officer can only manage the exam officer signature"})
		return
	}

	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	if err := queries.DeleteCRFSignatureAsset(ctx, kind); err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{"message": "signature removed"})
}

// listCRFSignatureAssets GET /crf-signatures — public to authenticated users
// (students need the signature image URLs to render them on the placement
// canvas), but only the image path is exposed, never anything sensitive.
func (server *Server) listCRFSignatureAssets(ctx *gin.Context) {
	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	assets, err := queries.ListCRFSignatureAssets(ctx)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	for i := range assets {
		server.signAssetLinks(&assets[i])
	}
	ctx.JSON(http.StatusOK, assets)
}

// uploadCRF POST /crf-signing/upload — student. Stores the raw PDF as a
// draft submission and returns the draft; signing happens client-side next.
func (server *Server) uploadCRF(ctx *gin.Context) {
	userID := getUserID(ctx)
	if userID == uuid.Nil {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	if student, err := server.store.GetStudentByUserId(ctx, userID); err == nil {
		if server.blockOnUnpaidDues(ctx, student, "your course form can be signed") {
			return
		}
	}

	var semester db.Semester
	if semIDStr := ctx.PostForm("semester_id"); semIDStr != "" {
		if semUUID, err := uuid.Parse(semIDStr); err == nil {
			if s, err := server.store.GetSemester(ctx, semUUID); err == nil {
				semester = s
			}
		}
	}
	if semester.ID == uuid.Nil {
		s, err := server.getOrResolveActiveSemester(ctx)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "no active semester"})
			return
		}
		semester = s
	}

	if _, err := queries.GetCRFSubmissionForUserSemester(ctx, userID, semester.ID); err == nil {
		ctx.JSON(http.StatusConflict, gin.H{"error": "you've already uploaded your course form for this semester"})
		return
	}

	file, header, err := ctx.Request.FormFile("file")
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "course form PDF is required"})
		return
	}
	defer file.Close()

	if strings.ToLower(filepath.Ext(header.Filename)) != ".pdf" {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "file must be a PDF"})
		return
	}

	originalPath, err := server.storage.SaveFile(header, "crf-signing/original")
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	submission, err := queries.CreateCRFSigningSubmission(ctx, userID, semester.ID, originalPath)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	kind := "crf_signing"
	server.notifyUser(ctx, userID, "general", "results", "normal", "Course form uploaded", "Your course form draft has been uploaded. Complete the signing steps to obtain the signed copy.", "/notifications", "View notifications", &kind, &submission.ID)
	server.signSubmissionLinks(&submission)
	ctx.JSON(http.StatusCreated, submission)
}

// saveCRFPlacements PUT /crf-signing/:id/placements — student. Persists the
// per-signer alignment the student made on their own form.
func (server *Server) saveCRFPlacements(ctx *gin.Context) {
	userID := getUserID(ctx)
	if userID == uuid.Nil {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid submission id"})
		return
	}

	submission, err := queries.GetCRFSigningSubmission(ctx, id)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "submission not found"})
		return
	}
	if submission.UserID != userID {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}
	if submission.Status != "draft" {
		ctx.JSON(http.StatusConflict, gin.H{"error": "this submission has already been approved"})
		return
	}

	var req struct {
		Placements db.CRFPlacements `json:"placements" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "placements is required"})
		return
	}

	// Every placement must reference a signature the admin has configured —
	// a student can't invent a signer kind.
	assets, err := queries.ListCRFSignatureAssets(ctx)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}
	known := map[string]bool{}
	for _, a := range assets {
		known[a.Kind] = true
	}
	for kind := range req.Placements {
		p := req.Placements[kind]
		if kind == "watermark" {
			// Anti-fraud verification watermark badge (student name, matric number, QR code).
			// This is generated dynamically and is not an admin signature asset.
			if p.Page < 1 || p.X < 0 || p.Y < 0 || p.Width <= 0 {
				ctx.JSON(http.StatusBadRequest, gin.H{"error": "watermark placement is out of range"})
				return
			}
			continue
		}
		if !crfSignatureKinds[kind] || !known[kind] {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("no %s signature is configured yet", kind)})
			return
		}
		if p.Page < 1 || p.X < 0 || p.Y < 0 || p.Width <= 0 {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("%s placement is out of range", kind)})
			return
		}
	}

	updated, err := queries.SaveCRFPlacements(ctx, id, req.Placements)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	server.signSubmissionLinks(&updated)
	ctx.JSON(http.StatusOK, updated)
}

// listMyCRFDrafts GET /crf-signing/drafts — the student's unfinished
// submissions (current-semester draft plus any backlog drafts), so a saved
// alignment can be resumed after a reload.
func (server *Server) listMyCRFDrafts(ctx *gin.Context) {
	userID := getUserID(ctx)
	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	drafts, err := queries.ListCRFDraftsForUser(ctx, userID)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	for i := range drafts {
		server.signSubmissionLinks(&drafts[i])
	}
	ctx.JSON(http.StatusOK, drafts)
}

// listMyCRFHistory GET /crf-signing/history — the student's completed and draft submission history
func (server *Server) listMyCRFHistory(ctx *gin.Context) {
	userID := getUserID(ctx)
	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	submissions, err := queries.ListCRFSubmissionsForUser(ctx, userID)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	for i := range submissions {
		server.signSubmissionLinks(&submissions[i])
	}
	ctx.JSON(http.StatusOK, submissions)
}

// listAllCRFHistory GET /crf-signing/all — hod/admin/delegated_admin. Returns all submissions with student, semester and session details.
func (server *Server) listAllCRFHistory(ctx *gin.Context) {
	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	submissions, err := queries.ListAllCRFSubmissions(ctx)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	for i := range submissions {
		if submissions[i].OriginalFilePath != "" {
			submissions[i].OriginalFilePath = server.uploads.SignStored(submissions[i].OriginalFilePath)
		}
		if submissions[i].SignedFilePath != "" {
			submissions[i].SignedFilePath = server.uploads.SignStored(submissions[i].SignedFilePath)
		}
	}
	ctx.JSON(http.StatusOK, submissions)
}

// previewCRFSubmission POST /crf-signing/:id/preview — student. Stamps the
// stored original with the SAVED placements and returns the PDF for review,
// WITHOUT persisting the signed copy or finalizing the submission. The
// student only approves after seeing this result.
func (server *Server) previewCRFSubmission(ctx *gin.Context) {
	userID := getUserID(ctx)
	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid submission id"})
		return
	}

	submission, err := queries.GetCRFSigningSubmission(ctx, id)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "submission not found"})
		return
	}
	if submission.UserID != userID {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}
	if len(submission.Placements) == 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "place at least one signature on your form first"})
		return
	}

	pdfBytes, err := os.ReadFile(server.storage.GetFullPath(submission.OriginalFilePath))
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	placementsJSON, err := json.Marshal(submission.Placements)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	stamped, err := server.stampCRFPDFWithPlacements(ctx, queries, pdfBytes, string(placementsJSON), submission.UserID, submission.ID)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx.Data(http.StatusOK, "application/pdf", stamped)
}

// approveCRF POST /crf-signing/:id/approve — student. Stamps the stored
// original with the saved placements, stores the signed copy, and finalizes
// the submission (one upload per semester).
func (server *Server) approveCRF(ctx *gin.Context) {
	userID := getUserID(ctx)
	if userID == uuid.Nil {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid submission id"})
		return
	}

	submission, err := queries.GetCRFSigningSubmission(ctx, id)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "submission not found"})
		return
	}
	if submission.UserID != userID {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}
	if submission.Status != "draft" {
		ctx.JSON(http.StatusConflict, gin.H{"error": "this submission has already been approved"})
		return
	}
	if len(submission.Placements) == 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "place at least one signature on your form before approving"})
		return
	}

	// Re-check dues at approve time too — a student could have accrued new
	// unpaid dues between upload and approve.
	if student, err := server.store.GetStudentByUserId(ctx, userID); err == nil {
		if server.blockOnUnpaidDues(ctx, student, "your course form can be signed") {
			return
		}
	}

	if server.requireCRFSigningFee(ctx, queries, submission) {
		return
	}

	pdfBytes, err := os.ReadFile(server.storage.GetFullPath(submission.OriginalFilePath))
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	placementsJSON, err := json.Marshal(submission.Placements)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	stamped, err := server.stampCRFPDFWithPlacements(ctx, queries, pdfBytes, string(placementsJSON), submission.UserID, submission.ID)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	signedPath, err := server.storage.SaveBytes(stamped, "crf-signing/signed", ".pdf")
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	final, err := queries.ApproveCRFSigningSubmission(ctx, id, signedPath)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	kind := "crf_signing"
	server.notifyUser(ctx, submission.UserID, "general", "results", "high", "Course form signed", "Your signed course form is ready. Sign in to download it.", "/notifications", "View notifications", &kind, &final.ID)
	server.signSubmissionLinks(&final)
	ctx.JSON(http.StatusOK, final)
}

// getMyCRFSubmission GET /crf-signing/mine — the student's current-semester
// submission if any (draft or completed); the page branches on status.
func (server *Server) getMyCRFSubmission(ctx *gin.Context) {
	userID := getUserID(ctx)
	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	semester, err := server.getOrResolveActiveSemester(ctx)
	if err != nil {
		ctx.JSON(http.StatusOK, nil)
		return
	}

	submission, err := queries.GetCRFSubmissionForUserSemester(ctx, userID, semester.ID)
	if err != nil {
		ctx.JSON(http.StatusOK, nil)
		return
	}

	server.signSubmissionLinks(&submission)
	ctx.JSON(http.StatusOK, submission)
}

// getCRFOriginal GET /crf-signing/:id/original — the student's stored
// UNSTAMPED form PDF, streamed for the placement canvas (drafts have no
// signed copy to download yet).
func (server *Server) getCRFOriginal(ctx *gin.Context) {
	userID := getUserID(ctx)
	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid submission id"})
		return
	}

	submission, err := queries.GetCRFSigningSubmission(ctx, id)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "submission not found"})
		return
	}
	if submission.UserID != userID && !canAccessCRFSubmissionStaff(ctx) {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}

	pdfBytes, err := os.ReadFile(server.storage.GetFullPath(submission.OriginalFilePath))
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.Data(http.StatusOK, "application/pdf", pdfBytes)
}

// downloadCRFSubmission GET /crf-signing/:id/download — the submitting
// student, or hod/admin/delegated_admin.
func (server *Server) downloadCRFSubmission(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid submission id"})
		return
	}

	queries, ok := server.store.(*db.Queries)
	if !ok {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	submission, err := queries.GetCRFSigningSubmission(ctx, id)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "submission not found"})
		return
	}

	if submission.UserID != getUserID(ctx) && !canAccessCRFSubmissionStaff(ctx) {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}

	if submission.Status != "completed" || submission.SignedFilePath == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "this submission hasn't been approved yet"})
		return
	}

	ctx.Redirect(http.StatusFound, server.uploads.SignStored(submission.SignedFilePath))
}

// Department stamp overlay sizing. The stamp is rendered as a 500x320 PNG
// and placed over each student-positioned signature at ~130pt wide
// (~83pt tall), slightly larger than the signature underneath it.
const (
	deptStampPxW      = 500
	deptStampPxH      = 320
	deptStampWidthPt  = 130.0
	deptStampHeightPt = 84.0
)

// departmentStampConfig returns the stamp text for the department bound to
// ctx, so the stamp's top line names that department. It refuses when no
// department is bound or the department has no name: a stamp is never made
// that does not name its department.
func departmentStampConfig(ctx context.Context) (utils.StampConfig, error) {
	dept, ok := tenant.From(ctx)
	if !ok {
		return utils.StampConfig{}, fmt.Errorf("could not render department stamp: no department is bound")
	}
	cfg, err := utils.StampConfigFor(dept.Name)
	if err != nil {
		return utils.StampConfig{}, fmt.Errorf("the department has no name set, so its stamp cannot be made")
	}
	return cfg, nil
}

// stampCRFPDFWithPlacements applies each configured signature image at the
// placements the student chose, plus a feint white-and-brown anti-fraud
// QR code watermark with the student's name on every page.
func (server *Server) stampCRFPDFWithPlacements(ctx context.Context, queries *db.Queries, pdfBytes []byte, placementsJSON string, userID uuid.UUID, submissionID uuid.UUID) ([]byte, error) {
	var placements db.CRFPlacements
	if err := json.Unmarshal([]byte(placementsJSON), &placements); err != nil {
		return nil, fmt.Errorf("invalid placements payload")
	}
	if len(placements) == 0 {
		return nil, fmt.Errorf("place at least one signature on your form before approving")
	}

	assets, err := queries.ListCRFSignatureAssets(ctx)
	if err != nil {
		return nil, fmt.Errorf("could not load signature assets")
	}
	assetByKind := make(map[string]db.CRFSignatureAsset, len(assets))
	for _, a := range assets {
		assetByKind[a.Kind] = a
	}

	stamps := make([]utils.SignatureStamp, 0, len(placements))
	hodStamps := make([]utils.SignatureStamp, 0, 1)
	for kind, p := range placements {
		if kind == "watermark" {
			continue // anti-fraud watermark badge (name, reg no, QR) is rendered separately below
		}
		asset, ok := assetByKind[kind]
		if !ok {
			continue // configured after the draft was saved — skip silently
		}
		stamp := utils.SignatureStamp{
			ImagePath: server.storage.GetFullPath(asset.FilePath),
			Page:      int(p.Page),
			X:         p.X,
			Y:         p.Y,
			Width:     p.Width,
			MaxHeight: p.MaxHeight,
		}
		if p.ShowDate && p.DateX != nil && p.DateY != nil {
			stamp.ShowDate = true
			stamp.DateX = *p.DateX
			stamp.DateY = *p.DateY
			stamp.DateFontSize = p.DateFontSize
		}
		stamps = append(stamps, stamp)
		if kind == "hod" {
			hodStamps = append(hodStamps, stamp)
		}
	}
	if len(stamps) == 0 {
		return nil, fmt.Errorf("none of the placed signatures are configured anymore — contact the department office")
	}

	// Department stamp: rendered once in memory (blue, with the University
	// of Uyo logo in the middle) and layered on top of the HOD signature only
	// (never on the Exam Officer signature).
	if len(hodStamps) > 0 {
		stampCfg, err := departmentStampConfig(ctx)
		if err != nil {
			return nil, err
		}
		stampPNG, err := utils.DeptStampPNG(deptStampPxW, deptStampPxH, stampCfg)
		if err != nil {
			return nil, fmt.Errorf("could not render department stamp")
		}
		for _, sig := range hodStamps {
			// Share the signature's bottom edge; centre over it when the
			// signature is wider than the stamp.
			stampX := sig.X
			if sig.Width > deptStampWidthPt {
				stampX = sig.X + (sig.Width-deptStampWidthPt)/2
			}
			stamps = append(stamps, utils.SignatureStamp{
				ImageData: stampPNG,
				Page:      sig.Page,
				X:         stampX,
				Y:         sig.Y,
				Width:     deptStampWidthPt,
				MaxHeight: deptStampHeightPt,
			})
		}
	}

	// Student Anti-Fraud Verification Watermark:
	// A small white-and-brown QR code badge with the student's name and matric number
	// is watermarked in a very feint but visible manner (opacity 0.32)
	// at the top-right corner of each page so that forms cannot be forged or duplicated.
	var studentName string
	var matricNumber string
	if student, err := server.store.GetStudentByUserId(ctx, userID); err == nil && student.MatricNumber != nil {
		matricNumber = *student.MatricNumber
	}
	if user, err := server.store.GetUser(ctx, userID); err == nil {
		if user.FullName != nil && *user.FullName != "" {
			studentName = *user.FullName
		} else {
			studentName = strings.TrimSpace(user.FirstName + " " + user.LastName)
		}
	}
	if studentName == "" {
		studentName = "STUDENT"
	}
	if matricNumber == "" {
		matricNumber = "OFFICIAL"
	}

	wmPNG, err := utils.GenerateCRFStudentWatermarkPNG(studentName, matricNumber, submissionID.String())
	if err == nil && len(wmPNG) > 0 {
		dims, err := api.PageDims(ctx, bytes.NewReader(pdfBytes), nil)
		const (
			defaultWmWidthPt  = 44.0
			defaultWmHeightPt = 50.0
			bottomMarginPt    = 42.0
			feintOpacity      = 1.0 // lightness is baked into the PNG alpha so pdfcpu sees consistent opacity=1 across all stamps
		)
		wmPlacement, hasCustomWM := placements["watermark"]

		if err == nil && len(dims) > 0 {
			for pageNum, dim := range dims {
				page := pageNum + 1
				wmWidth := defaultWmWidthPt
				wmHeight := defaultWmHeightPt
				if hasCustomWM && wmPlacement.Width > 0 {
					wmWidth = wmPlacement.Width
				}
				if hasCustomWM && wmPlacement.MaxHeight > 0 {
					wmHeight = wmPlacement.MaxHeight
				}

				var posX, posY float64
				if hasCustomWM && (wmPlacement.Page == 0 || int(wmPlacement.Page) == page) {
					posX = wmPlacement.X
					posY = wmPlacement.Y
				} else {
					// Default: centered at the bottom
					posX = (float64(dim.Width) - wmWidth) / 2
					posY = bottomMarginPt
				}

				if posX < 0 {
					posX = bottomMarginPt
				}
				if posY < 0 {
					posY = bottomMarginPt
				}
				stamps = append(stamps, utils.SignatureStamp{
					ImageData: wmPNG,
					Page:      page,
					X:         posX,
					Y:         posY,
					Width:     wmWidth,
					MaxHeight: wmHeight,
					Opacity:   feintOpacity,
				})
			}
		} else {
			stamps = append(stamps, utils.SignatureStamp{
				ImageData: wmPNG,
				Page:      1,
				X:         275.0,
				Y:         14.0,
				Width:     defaultWmWidthPt,
				MaxHeight: defaultWmHeightPt,
				Opacity:   feintOpacity,
			})
		}
	}

	stamped, err := utils.StampSignatures(pdfBytes, stamps)
	if err != nil {
		fmt.Printf("StampSignatures failed: %v\n", err)
		return nil, fmt.Errorf("could not sign this PDF: %w", err)
	}
	return stamped, nil
}
