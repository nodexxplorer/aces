package api

import (
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/aces/backend/internal/auth"
	db "github.com/aces/backend/internal/db/sql"
	"github.com/aces/backend/internal/payment"
	"github.com/aces/backend/internal/tenant"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"
)

// ─── Request/Response types ───────────────────────────────────────────────────

// ── Dues ──

type createDueRequest struct {
	Name        string  `json:"name"         binding:"required"`
	Description *string `json:"description"`
	Type        string  `json:"type"         binding:"required,oneof=dept_dues class_dues materials transcript_fee other"`
	Amount      string  `json:"amount"       binding:"required"`
	Level       *int32  `json:"level"`
	SessionID   *string `json:"session_id"   binding:"omitempty,uuid"`
	SemesterID  *string `json:"semester_id"  binding:"omitempty,uuid"`
	Deadline    *string `json:"deadline"` // RFC3339
}

type updateDueRequest struct {
	Name        string  `json:"name"         binding:"required"`
	Description *string `json:"description"`
	Type        string  `json:"type"         binding:"required,oneof=dept_dues class_dues materials transcript_fee other"`
	Amount      string  `json:"amount"       binding:"required"`
	Level       *int32  `json:"level"`
	Deadline    *string `json:"deadline"` // RFC3339
	IsActive    bool    `json:"is_active"`
}

type listDuesQuery struct {
	Limit  int32 `form:"limit"  binding:"min=1,max=100"`
	Offset int32 `form:"offset" binding:"min=0"`
}

type listDuesByLevelQuery struct {
	Level int32 `form:"level"`
}

// ── Cart ──

type addToCartRequest struct {
	StudentID string `json:"student_id"`
	DueID     string `json:"due_id"     binding:"required,uuid"`
	// Amount is accepted for backward compatibility with existing clients but is
	// never trusted — the server always uses the amount on the Due record.
	Amount string `json:"amount"`
}

// ── Batches ──

type createPaymentBatchRequest struct {
	// StudentID and TotalAmount are accepted for backward compatibility with
	// existing clients but are never trusted — the server always derives the
	// student from the authenticated session and the total from their cart.
	StudentID         string  `json:"student_id"`
	TotalAmount       string  `json:"total_amount"`
	PaystackReference *string `json:"paystack_reference"`
}

type listStudentBatchesQuery struct {
	Limit  int32 `form:"limit"  binding:"min=1,max=100"`
	Offset int32 `form:"offset" binding:"min=0"`
}

type updateBatchStatusRequest struct {
	Status     string  `json:"status"      binding:"required,oneof=pending completed failed refunded"`
	PaidAt     *string `json:"paid_at"` // RFC3339
	ReceiptUrl *string `json:"receipt_url"`
}

// ── Payments ──

type createPaymentRequest struct {
	// StudentID, Type, and Amount are accepted for backward compatibility with
	// existing clients but are never trusted — the server always derives the
	// student from the authenticated session and the type/amount from the
	// canonical Due record.
	StudentID         string  `json:"student_id"`
	BatchID           *string `json:"batch_id"           binding:"omitempty,uuid"`
	DueID             string  `json:"due_id"             binding:"required,uuid"`
	Type              string  `json:"type"`
	ItemName          string  `json:"item_name"          binding:"required"`
	Amount            string  `json:"amount"`
	PaystackReference *string `json:"paystack_reference"`
}

type listStudentPaymentsQuery struct {
	Limit  int32 `form:"limit"  binding:"min=1,max=100"`
	Offset int32 `form:"offset" binding:"min=0"`
}

type updatePaymentStatusRequest struct {
	Status string  `json:"status" binding:"required,oneof=pending completed failed refunded"`
	PaidAt *string `json:"paid_at"` // RFC3339
}

type checkDuePaidQuery struct {
	StudentID string `form:"student_id" binding:"omitempty,uuid"`
	DueID     string `form:"due_id"     binding:"required,uuid"`
}

// ─── Helpers ──────────────────────────────────────────────────────────────────

// resolveStudentIDForPaymentRead returns the student ID a caller is allowed to read
// payment data for: their own ID for any non-staff caller (student, class_rep, etc.),
// or the requested path param if they hold a staff/admin role. Gating on "not staff"
// rather than "is exactly student" avoids two bugs: non-student non-staff roles (e.g.
// class_rep, whose base users.role isn't literally "student") being sent down the
// path-param branch with a user ID that doesn't match any students.id and getting
// zero results, and any authenticated non-staff caller being able to read another
// student's payment history by passing their ID in the URL.
//
// A caller who *also* holds a staff role (e.g. a student who is additionally a
// dept_bursar) needs one more check: the self-service frontend page
// (getStudentPayments in frontend/src/api/payments.ts) always puts the
// caller's own *user* ID in the URL, not a students.id — fine for a plain
// student (self-resolved above), but a staff-role holder used to skip
// straight to trusting that URL value as if it were an arbitrary target
// student's students.id, which it never is on this code path. The query then
// matched zero rows for someone with real payment history. Comparing the
// path param against the caller's own user ID first — before falling back to
// "trust it, this must be staff looking up someone else" — fixes that
// without touching role-checking at all.
func (server *Server) resolveStudentIDForPaymentRead(ctx *gin.Context, pathParam string) (uuid.UUID, error) {
	if !isStaffRole(ctx, capManageFinance) {
		return server.getStudentIDFromUser(ctx)
	}
	if parsed, err := uuid.Parse(pathParam); err == nil && parsed == getUserID(ctx) {
		return server.getStudentIDFromUser(ctx)
	}
	return uuid.Parse(pathParam)
}

// isStaffRole reports whether the caller holds a staff role for the area c. Bursars
// and the HOD act directly. A delegated admin needs a grant for c.
func isStaffRole(ctx *gin.Context, c AdminCapability) bool {
	return staffAccess(ctx, c, "hod", "admin", "delegated_admin", "bursar_dept", "bursar_class")
}

// ─── Dues Handlers ────────────────────────────────────────────────────────────

// createDue POST /payments/dues
func (server *Server) createDue(ctx *gin.Context) {
	var req createDueRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	amount, err := decimal.NewFromString(req.Amount)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid amount"})
		return
	}

	createdBy := getUserID(ctx)
	if createdBy == uuid.Nil {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	params := db.CreateDueParams{
		Name:        req.Name,
		Description: req.Description,
		Type:        db.PaymentType(req.Type),
		Amount:      amount,
		Level:       req.Level,
		CreatedBy:   createdBy,
	}

	if req.SessionID != nil {
		sid, err := uuid.Parse(*req.SessionID)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid session_id"})
			return
		}
		params.SessionID = pgtype.UUID{Bytes: sid, Valid: true}
	}

	if req.SemesterID != nil {
		semID, err := uuid.Parse(*req.SemesterID)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid semester_id"})
			return
		}
		params.SemesterID = pgtype.UUID{Bytes: semID, Valid: true}
	}

	if req.Deadline != nil {
		t, err := time.Parse(time.RFC3339, *req.Deadline)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid deadline, expected RFC3339"})
			return
		}
		params.Deadline = pgtype.Timestamptz{Time: t, Valid: true}
	}

	due, err := server.store.CreateDue(ctx, params)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	if server.notificationsFull != nil {
		bgCtx, cancel := tenant.Detach(ctx, 10*time.Second)
		go func(dueName, amountStr string, level *int32, senderID uuid.UUID) {
			defer cancel()

			title := "New Due: " + dueName
			message := fmt.Sprintf("A new due of ₦%s has been added: %s.", amountStr, dueName)
			if level != nil {
				_, err := server.notificationsFull.BroadcastNotification(
					bgCtx, title, message, "dues", "normal", "level", nil, *level, &senderID,
				)
				if err != nil {
					log.Printf("[due-notif] broadcast to level %d failed: %v", *level, err)
				}
				return
			}
			// Department-wide due (no level) — students specifically, not
			// every active user (lecturers/hod/bursars aren't the audience
			// for a class/department due).
			_, err := server.notificationsFull.BroadcastNotification(
				bgCtx, title, message, "dues", "normal", "role", []string{"student"}, 0, &senderID,
			)
			if err != nil {
				log.Printf("[due-notif] broadcast failed: %v", err)
			}
		}(due.Name, amount.String(), req.Level, createdBy)
	}

	ctx.JSON(http.StatusCreated, due)
}

// getDue GET /payments/dues/:id
func (server *Server) getDue(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid due id"})
		return
	}

	due, err := server.store.GetDue(ctx, id)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "due not found"})
		return
	}

	ctx.JSON(http.StatusOK, due)
}

// listDues GET /payments/dues
func (server *Server) listDues(ctx *gin.Context) {
	var q listDuesQuery
	_ = ctx.ShouldBindQuery(&q)
	if q.Limit == 0 {
		q.Limit = 100
	}
	dues, err := server.store.ListDues(ctx, db.ListDuesParams{
		Limit:  q.Limit,
		Offset: q.Offset,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, dues)
}

// listDuesByLevel GET /payments/dues/level
func (server *Server) listDuesByLevel(ctx *gin.Context) {
	var q listDuesByLevelQuery
	_ = ctx.ShouldBindQuery(&q)

	if q.Level > 0 {
		dues, err := server.store.ListDuesByLevel(ctx, &q.Level)
		if err != nil {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		ctx.JSON(http.StatusOK, dues)
		return
	}

	// No level specified - return all active dues
	dues, err := server.store.ListDues(ctx, db.ListDuesParams{
		Limit:  100,
		Offset: 0,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, dues)
}

// updateDue PUT /payments/dues/:id
func (server *Server) updateDue(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid due id"})
		return
	}

	var req updateDueRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	amount, err := decimal.NewFromString(req.Amount)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid amount"})
		return
	}

	params := db.UpdateDueParams{
		ID:          id,
		Name:        req.Name,
		Description: req.Description,
		Type:        db.PaymentType(req.Type),
		Amount:      amount,
		Level:       req.Level,
		IsActive:    req.IsActive,
	}

	if req.Deadline != nil {
		t, err := time.Parse(time.RFC3339, *req.Deadline)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid deadline, expected RFC3339"})
			return
		}
		params.Deadline = pgtype.Timestamptz{Time: t, Valid: true}
	}

	due, err := server.store.UpdateDue(ctx, params)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, due)
}

// deleteDue DELETE /payments/dues/:id
func (server *Server) deleteDue(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid due id"})
		return
	}

	if err := server.store.DeleteDue(ctx, id); err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{"message": "due deactivated successfully"})
}

// ─── Cart Handlers ────────────────────────────────────────────────────────────

// addToCart POST /payments/cart
func (server *Server) addToCart(ctx *gin.Context) {
	var req addToCartRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	// Resolve student_id from JWT (user.id → students.id)
	studentID, err := server.getStudentIDFromUser(ctx)
	if err != nil {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "internal server error"})
		return
	}

	dueID, err := uuid.Parse(req.DueID)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid due_id"})
		return
	}

	// Never trust a client-supplied amount for anything that will be charged.
	// The amount always comes from the canonical Due record on the server.
	due, err := server.store.GetDue(ctx, dueID)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "due not found"})
		return
	}
	if !due.IsActive {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "this due is no longer active"})
		return
	}

	// AddToCart is a plain INSERT with no uniqueness constraint on
	// (student_id, due_id), so without this check a student could add the
	// same due twice and be double-charged at checkout.
	existingItems, err := server.store.ListStudentCart(ctx, studentID)
	if err == nil {
		for _, existing := range existingItems {
			if existing.DueID == dueID {
				ctx.JSON(http.StatusConflict, gin.H{"error": "this due is already in your cart"})
				return
			}
		}
	}

	item, err := server.store.AddToCart(ctx, db.AddToCartParams{
		StudentID: studentID,
		DueID:     dueID,
		Amount:    due.Amount,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusCreated, item)
}

// listStudentCart GET /payments/cart/:student_id
func (server *Server) listStudentCart(ctx *gin.Context) {
	studentID, err := server.getStudentIDFromUser(ctx)
	if err != nil {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "internal server error"})
		return
	}

	items, err := server.store.ListStudentCart(ctx, studentID)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, items)
}

// removeFromCart DELETE /payments/cart/:id
func (server *Server) removeFromCart(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid cart item id"})
		return
	}

	// Students can only remove items from their own cart.
	if !isStaffRole(ctx, capManageFinance) {
		studentID, err := server.getStudentIDFromUser(ctx)
		if err != nil {
			ctx.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
			return
		}
		cartItems, err := server.store.ListStudentCart(ctx, studentID)
		if err != nil {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
		found := false
		for _, item := range cartItems {
			if item.ID == id {
				found = true
				break
			}
		}
		if !found {
			ctx.JSON(http.StatusNotFound, gin.H{"error": "cart item not found"})
			return
		}
	}

	if err := server.store.RemoveFromCart(ctx, id); err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{"message": "item removed from cart"})
}

// clearStudentCart DELETE /payments/cart/student/:student_id
func (server *Server) clearStudentCart(ctx *gin.Context) {
	studentID, err := server.getStudentIDFromUser(ctx)
	if err != nil {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "internal server error"})
		return
	}

	if err := server.store.ClearStudentCart(ctx, studentID); err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{"message": "cart cleared successfully"})
}

// ─── Batch Handlers ───────────────────────────────────────────────────────────

// createPaymentBatch POST /payments/batches
func (server *Server) createPaymentBatch(ctx *gin.Context) {
	var req createPaymentBatchRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	// Never trust student_id from the request body — this endpoint is
	// student-only, so the caller can only ever create a batch for themselves.
	studentID, err := server.getStudentIDFromUser(ctx)
	if err != nil {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "internal server error"})
		return
	}

	// Never trust a client-supplied total_amount — it always comes from
	// summing the student's server-priced cart, not from the request body.
	cartItems, err := server.store.ListStudentCart(ctx, studentID)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}
	if len(cartItems) == 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "cart is empty"})
		return
	}
	totalAmount := decimal.Zero
	for _, item := range cartItems {
		totalAmount = totalAmount.Add(item.Amount)
	}

	batch, err := server.store.CreatePaymentBatch(ctx, db.CreatePaymentBatchParams{
		StudentID:         studentID,
		TotalAmount:       totalAmount,
		PaystackReference: req.PaystackReference,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusCreated, batch)
}

// getPaymentBatch GET /payments/batches/:id
func (server *Server) getPaymentBatch(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid batch id"})
		return
	}

	batch, err := server.store.GetPaymentBatch(ctx, id)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "payment batch not found"})
		return
	}

	if !isStaffRole(ctx, capManageFinance) {
		studentID, err := server.getStudentIDFromUser(ctx)
		if err != nil || batch.StudentID != studentID {
			ctx.JSON(http.StatusNotFound, gin.H{"error": "payment batch not found"})
			return
		}
	}

	ctx.JSON(http.StatusOK, batch)
}

// listStudentPaymentBatches GET /payments/batches/student/:student_id
func (server *Server) listStudentPaymentBatches(ctx *gin.Context) {
	studentID, err := server.resolveStudentIDForPaymentRead(ctx, ctx.Param("student_id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid student_id"})
		return
	}

	var q listStudentBatchesQuery
	_ = ctx.ShouldBindQuery(&q)
	if q.Limit == 0 {
		q.Limit = 50
	}

	batches, err := server.store.ListStudentPaymentBatches(ctx, db.ListStudentPaymentBatchesParams{
		StudentID: studentID,
		Limit:     q.Limit,
		Offset:    q.Offset,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, batches)
}

// updatePaymentBatchStatus PUT /payments/batches/:id/status
func (server *Server) updatePaymentBatchStatus(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid batch id"})
		return
	}

	var req updateBatchStatusRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	params := db.UpdatePaymentBatchStatusParams{
		ID:         id,
		Status:     db.PaymentStatus(req.Status),
		ReceiptUrl: req.ReceiptUrl,
	}

	if req.PaidAt != nil {
		t, err := time.Parse(time.RFC3339, *req.PaidAt)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid paid_at, expected RFC3339"})
			return
		}
		params.PaidAt = pgtype.Timestamptz{Time: t, Valid: true}
	}

	batch, err := server.store.UpdatePaymentBatchStatus(ctx, params)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	if student, err := server.store.GetStudent(ctx, batch.StudentID); err == nil {
		eType := "payment_batch"
		eID := batch.ID
		server.notifyUser(
			ctx,
			student.UserID,
			"payment",
			"dues",
			"normal",
			"Payment Batch Updated",
			fmt.Sprintf("Your payment batch status was updated to %s.", batch.Status),
			"/payments",
			"View Dues",
			&eType,
			&eID,
		)
	}

	ctx.JSON(http.StatusOK, batch)
}

// listBatchPayments GET /payments/batches/:id/payments
func (server *Server) listBatchPayments(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid batch id"})
		return
	}

	if !isStaffRole(ctx, capManageFinance) {
		batch, err := server.store.GetPaymentBatch(ctx, id)
		if err != nil {
			ctx.JSON(http.StatusNotFound, gin.H{"error": "payment batch not found"})
			return
		}
		studentID, err := server.getStudentIDFromUser(ctx)
		if err != nil || batch.StudentID != studentID {
			ctx.JSON(http.StatusNotFound, gin.H{"error": "payment batch not found"})
			return
		}
	}

	payments, err := server.store.ListBatchPayments(ctx, pgtype.UUID{Bytes: id, Valid: true})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, payments)
}

// ─── Payment Handlers ─────────────────────────────────────────────────────────

// createPayment POST /payments
func (server *Server) createPayment(ctx *gin.Context) {
	var req createPaymentRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	// Never trust student_id from the request body either — this endpoint is
	// student-only, so the caller can only ever create a payment for themselves.
	studentID, err := server.getStudentIDFromUser(ctx)
	if err != nil {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "internal server error"})
		return
	}

	dueID, err := uuid.Parse(req.DueID)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid due_id"})
		return
	}

	// Never trust a client-supplied amount or type for anything that will be
	// charged — both always come from the canonical Due record on the server.
	due, err := server.store.GetDue(ctx, dueID)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "due not found"})
		return
	}
	if !due.IsActive {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "this due is no longer active"})
		return
	}

	params := db.CreatePaymentParams{
		StudentID:         studentID,
		DueID:             pgtype.UUID{Bytes: dueID, Valid: true},
		Type:              due.Type,
		ItemName:          req.ItemName,
		Amount:            due.Amount,
		PaystackReference: req.PaystackReference,
	}

	if req.BatchID != nil {
		bid, err := uuid.Parse(*req.BatchID)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid batch_id"})
			return
		}
		params.BatchID = pgtype.UUID{Bytes: bid, Valid: true}
	}

	payment, err := server.store.CreatePayment(ctx, params)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusCreated, payment)
}

// getPayment GET /payments/:id
func (server *Server) getPayment(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid payment id"})
		return
	}

	payment, err := server.store.GetPayment(ctx, id)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "payment not found"})
		return
	}

	if !isStaffRole(ctx, capManageFinance) {
		studentID, err := server.getStudentIDFromUser(ctx)
		if err != nil || payment.StudentID != studentID {
			ctx.JSON(http.StatusNotFound, gin.H{"error": "payment not found"})
			return
		}
	}

	ctx.JSON(http.StatusOK, payment)
}

// listStudentPayments GET /payments/student/:student_id
func (server *Server) listStudentPayments(ctx *gin.Context) {
	studentID, err := server.resolveStudentIDForPaymentRead(ctx, ctx.Param("student_id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid student_id"})
		return
	}

	var q listStudentPaymentsQuery
	_ = ctx.ShouldBindQuery(&q)
	if q.Limit == 0 {
		q.Limit = 50
	}

	payments, err := server.store.ListStudentPayments(ctx, db.ListStudentPaymentsParams{
		StudentID: studentID,
		Limit:     q.Limit,
		Offset:    q.Offset,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, payments)
}

// updatePaymentStatus PUT /payments/:id/status
func (server *Server) updatePaymentStatus(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid payment id"})
		return
	}

	var req updatePaymentStatusRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	params := db.UpdatePaymentStatusParams{
		ID:     id,
		Status: db.PaymentStatus(req.Status),
	}

	if req.PaidAt != nil {
		t, err := time.Parse(time.RFC3339, *req.PaidAt)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid paid_at, expected RFC3339"})
			return
		}
		params.PaidAt = pgtype.Timestamptz{Time: t, Valid: true}
	}

	payment, err := server.store.UpdatePaymentStatus(ctx, params)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	// This is a manual status override with no Paystack cross-check — unlike
	// verifyPayment, which stamps verified_by/verified_at correctly. Stamp
	// the same fields here so the override leaves an audit trail too,
	// matching the pattern recordManualPayment already uses.
	if queries, ok := server.store.(*db.Queries); ok {
		_, _ = queries.GetDB().Exec(ctx, `
			UPDATE payments SET recorded_by = $2, verified_by = $2, verified_at = NOW()
			WHERE id = $1
		`, payment.ID, getUserID(ctx))
	}

	if student, err := server.store.GetStudent(ctx, payment.StudentID); err == nil {
		eType := "payment"
		eID := payment.ID
		server.notifyUser(
			ctx,
			student.UserID,
			"payment",
			"dues",
			"normal",
			"Payment Status Updated",
			fmt.Sprintf("Your payment for %s status was updated to %s.", payment.ItemName, payment.Status),
			"/payments",
			"View Dues",
			&eType,
			&eID,
		)
	}

	ctx.JSON(http.StatusOK, payment)
}

// verifyPayment POST /payments/:id/verify
func (server *Server) verifyPayment(ctx *gin.Context) {
	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid payment id"})
		return
	}

	// Who verified this payment is an audit-trail fact, not something a caller
	// gets to assert — always derive it from the authenticated session.
	verifiedBy := getUserID(ctx)
	if verifiedBy == uuid.Nil {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	paymentRecord, err := server.store.GetPayment(ctx, id)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "payment not found"})
		return
	}

	if paymentRecord.Status == "completed" {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "payment already verified"})
		return
	}

	if paymentRecord.PaystackReference != nil && *paymentRecord.PaystackReference != "" {
		paystackClient := payment.NewPaystackClient(server.config.PaystackSecretKey, server.config.PaystackPublicKey)
		psResp, err := paystackClient.VerifyPayment(*paymentRecord.PaystackReference)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
			return
		}
		if psResp.Data.Status != "success" {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "payment not successful on Paystack (status: " + psResp.Data.Status + ")"})
			return
		}
		// Never trust status=="success" alone — confirm Paystack actually
		// collected at least what this payment is for before crediting it.
		expectedKobo := paymentRecord.Amount.Mul(decimal.NewFromInt(100)).IntPart()
		if psResp.Data.Amount < expectedKobo {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("amount mismatch: Paystack shows %d kobo paid, expected at least %d kobo", psResp.Data.Amount, expectedKobo)})
			return
		}
	}

	payment, err := server.store.VerifyPayment(ctx, db.VerifyPaymentParams{
		ID:         id,
		VerifiedBy: pgtype.UUID{Bytes: verifiedBy, Valid: true},
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	if student, err := server.store.GetStudent(ctx, payment.StudentID); err == nil {
		eType := "payment"
		eID := payment.ID
		server.notifyUser(
			ctx,
			student.UserID,
			"payment",
			"dues",
			"high",
			"Payment Verified",
			fmt.Sprintf("Your payment of ₦%s for %s has been verified.", payment.Amount.String(), payment.ItemName),
			"/payments",
			"View Dues",
			&eType,
			&eID,
		)
	}

	ctx.JSON(http.StatusOK, payment)
}

// getStudentPaymentSummary GET /payments/summary/:student_id
func (server *Server) getStudentPaymentSummary(ctx *gin.Context) {
	studentID, err := server.resolveStudentIDForPaymentRead(ctx, ctx.Param("student_id"))
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid student_id"})
		return
	}

	summary, err := server.store.GetStudentPaymentSummary(ctx, studentID)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, summary)
}

// checkDuePaid GET /payments/check-paid
func (server *Server) checkDuePaid(ctx *gin.Context) {
	var q checkDuePaidQuery
	if err := ctx.ShouldBindQuery(&q); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	dueID, err := uuid.Parse(q.DueID)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid due_id"})
		return
	}

	// For students always resolve from JWT — ignore any supplied student_id.
	// Staff may optionally pass a student_id to check on behalf of a student.
	var studentID uuid.UUID
	if isStaffRole(ctx, capManageFinance) && q.StudentID != "" {
		studentID, err = uuid.Parse(q.StudentID)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid student_id"})
			return
		}
	} else {
		studentID, err = server.getStudentIDFromUser(ctx)
		if err != nil {
			ctx.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
			return
		}
	}

	isPaid, err := server.store.CheckDuePaid(ctx, db.CheckDuePaidParams{
		StudentID: studentID,
		DueID:     pgtype.UUID{Bytes: dueID, Valid: true},
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"student_id": studentID.String(),
		"due_id":     q.DueID,
		"is_paid":    isPaid,
	})
}

type listAllPaymentsQuery struct {
	Limit  int32 `form:"limit"  binding:"min=1,max=100"`
	Offset int32 `form:"offset" binding:"min=0"`
}

type getPaymentByReferenceQuery struct {
	Reference string `form:"reference" binding:"required"`
}

type checkoutRequest struct {
	PaymentID string `json:"payment_id" binding:"required,uuid"`
	Email     string `json:"email"      binding:"required,email"`
}

// initializeCheckout POST /payments/checkout
func (server *Server) initializeCheckout(ctx *gin.Context) {
	var req checkoutRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	paymentID, err := uuid.Parse(req.PaymentID)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid payment_id"})
		return
	}

	// Fetch payment
	paymentRecord, err := server.store.GetPayment(ctx, paymentID)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "payment not found"})
		return
	}

	// Ownership check: students can only check out their own payments.
	if !isStaffRole(ctx, capManageFinance) {
		ownStudentID, err := server.getStudentIDFromUser(ctx)
		if err != nil || ownStudentID != paymentRecord.StudentID {
			ctx.JSON(http.StatusForbidden, gin.H{"error": "not authorized to check out this payment"})
			return
		}
	}

	if paymentRecord.Status == "completed" {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "payment already completed"})
		return
	}

	// Determine reference
	reference := ""
	if paymentRecord.PaystackReference != nil && *paymentRecord.PaystackReference != "" {
		reference = *paymentRecord.PaystackReference
	} else {
		reference = fmt.Sprintf("ACES-%s-%d", paymentRecord.ID.String()[:8], time.Now().Unix())
		// Update reference in DB using raw query via GetDB
		if q, ok := server.store.(interface{ GetDB() db.DBTX }); ok {
			_, err = q.GetDB().Exec(ctx, "UPDATE payments SET paystack_reference = $1 WHERE id = $2", reference, paymentRecord.ID)
			if err != nil {
				ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
				return
			}
		}
	}

	// Initialize Paystack payment
	amountKobo := paymentRecord.Amount.Mul(decimal.NewFromInt(100)).IntPart()
	paystackClient := payment.NewPaystackClient(server.config.PaystackSecretKey, server.config.PaystackPublicKey)

	paystackReq := payment.InitPaymentRequest{
		Email:       req.Email,
		Amount:      amountKobo,
		Reference:   reference,
		CallbackURL: fmt.Sprintf("%s/payments/confirmation", server.config.FrontendPublicURL),
		Metadata: payment.Metadata{
			"payment_id": paymentRecord.ID.String(),
			"student_id": paymentRecord.StudentID.String(),
		},
	}

	// Route the fee portion (₦200 signing fee, ₦200×count backlog fee, or ₦300 due processing fee)
	// to the configured fee subaccount while keeping the department's share in the main account.
	feeAmount := decimal.Zero
	if paymentRecord.ItemName == "Course Form Signing Fee" {
		feeAmount = paymentRecord.Amount
	} else if strings.HasPrefix(paymentRecord.ItemName, "Course Form Signing — Backlog") {
		if q, ok := server.store.(interface{ GetDB() db.DBTX }); ok {
			var count int32
			if err := q.GetDB().QueryRow(ctx, `SELECT requested_count FROM crf_backlog_requests WHERE payment_id = $1`, paymentRecord.ID).Scan(&count); err == nil && count > 0 {
				feeAmount = crfSigningFee.Mul(decimal.NewFromInt32(count))
			}
		}
	} else if paymentRecord.DueID.Valid {
		if due, err := server.store.GetDue(ctx, paymentRecord.DueID.Bytes); err == nil && paymentRecord.Amount.GreaterThan(due.Amount) {
			feeAmount = paymentRecord.Amount.Sub(due.Amount)
		}
	}
	server.applyFeeSubaccountSplit(ctx, &paystackReq, paymentRecord.Amount, feeAmount)

	resp, err := paystackClient.InitializePayment(paystackReq)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "checkout initialized",
		"data": gin.H{
			"authorization_url": resp.Data.AuthorizationURL,
			"reference":         resp.Data.Reference,
			"access_code":       resp.Data.AccessCode,
		},
	})
}

// checkoutCart POST /payments/checkout-cart
func (server *Server) checkoutCart(ctx *gin.Context) {
	studentID, err := server.getStudentIDFromUser(ctx)
	if err != nil {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "could not identify student"})
		return
	}

	cartItems, err := server.store.ListStudentCart(ctx, studentID)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}
	if len(cartItems) == 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "cart is empty"})
		return
	}

	duesTotal := decimal.Zero
	for _, item := range cartItems {
		duesTotal = duesTotal.Add(item.Amount)
	}
	// Each dues item carries its own processing charge, baked into its amount
	// so there is no separate "Processing Charge" receipt row.
	totalCharge := duesCheckoutCharge.Mul(decimal.NewFromInt(int64(len(cartItems))))
	totalAmount := duesTotal.Add(totalCharge)

	batch, err := server.store.CreatePaymentBatch(ctx, db.CreatePaymentBatchParams{
		StudentID:   studentID,
		TotalAmount: totalAmount,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	reference := fmt.Sprintf("ACES-%s-%d", batch.ID.String()[:8], time.Now().Unix())
	batchID := batch.ID

	for _, item := range cartItems {
		due, err := server.store.GetDue(ctx, item.DueID)
		itemName := "Due Payment"
		dueType := db.PaymentType("other")
		if err == nil {
			itemName = due.Name
			dueType = due.Type
		}
		// The processing charge is added to the dues amount so each payment
		// row reflects the full price the student paid for that due.
		_, err = server.store.CreatePayment(ctx, db.CreatePaymentParams{
			StudentID:         studentID,
			BatchID:           pgtype.UUID{Bytes: batchID, Valid: true},
			DueID:             pgtype.UUID{Bytes: item.DueID, Valid: true},
			Type:              dueType,
			ItemName:          itemName,
			Amount:            item.Amount.Add(duesCheckoutCharge),
			PaystackReference: &reference,
		})
		if err != nil {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
	}

	if q, ok := server.store.(interface{ GetDB() db.DBTX }); ok {
		_, _ = q.GetDB().Exec(ctx, "UPDATE payment_batches SET paystack_reference = $1 WHERE id = $2", reference, batchID)
	}

	paystackClient := payment.NewPaystackClient(server.config.PaystackSecretKey, server.config.PaystackPublicKey)

	claimsVal, exists := ctx.Get("claims")
	if !exists {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "unauthorized"})
		return
	}
	claims, ok := claimsVal.(*auth.Claims)
	if !ok {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "unauthorized"})
		return
	}

	cartReq := payment.InitPaymentRequest{
		Email:       claims.Email,
		Amount:      totalAmount.Mul(decimal.NewFromInt(100)).IntPart(),
		Reference:   reference,
		CallbackURL: fmt.Sprintf("%s/payments/confirmation", server.config.FrontendPublicURL),
		Metadata: payment.Metadata{
			"batch_id":   batchID.String(),
			"student_id": studentID.String(),
		},
	}
	server.applyFeeSubaccountSplit(ctx, &cartReq, totalAmount, totalCharge)

	resp, err := paystackClient.InitializePayment(cartReq)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "unable to initialize payment gateway"})
		return
	}

	_ = server.store.ClearStudentCart(ctx, studentID)

	ctx.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "checkout initialized",
		"data": gin.H{
			"authorization_url": resp.Data.AuthorizationURL,
			"reference":         resp.Data.Reference,
			"access_code":       resp.Data.AccessCode,
			"batch_id":          batchID.String(),
		},
	})
}

// listAllPayments GET /payments
func (server *Server) listAllPayments(ctx *gin.Context) {
	var q listAllPaymentsQuery
	_ = ctx.ShouldBindQuery(&q)
	if q.Limit == 0 {
		q.Limit = 50
	}

	payments, err := server.store.ListAllPayments(ctx, db.ListAllPaymentsParams{
		Limit:  q.Limit,
		Offset: q.Offset,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, payments)
}

// listRecentVerifiedPayments GET /payments/recent-verified
func (server *Server) listRecentVerifiedPayments(ctx *gin.Context) {
	var q listAllPaymentsQuery
	_ = ctx.ShouldBindQuery(&q)
	if q.Limit == 0 {
		q.Limit = 50
	}

	payments, err := server.store.ListRecentVerifiedPayments(ctx, db.ListRecentVerifiedPaymentsParams{
		Limit:  q.Limit,
		Offset: q.Offset,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, payments)
}

// getPaymentByReference GET /payments/by-reference?reference=XXX
func (server *Server) getPaymentByReference(ctx *gin.Context) {
	var q getPaymentByReferenceQuery
	if err := ctx.ShouldBindQuery(&q); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	payment, err := server.store.GetPaymentByReference(ctx, &q.Reference)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "payment not found for this reference"})
		return
	}

	ctx.JSON(http.StatusOK, payment)
}

// getMyPaymentByReference GET /payments/my-reference?reference=XXX
// Student-accessible endpoint to look up their own payment by Paystack reference.
func (server *Server) getMyPaymentByReference(ctx *gin.Context) {
	var q getPaymentByReferenceQuery
	if err := ctx.ShouldBindQuery(&q); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "reference is required"})
		return
	}

	payment, err := server.store.GetPaymentByReference(ctx, &q.Reference)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "payment not found for this reference"})
		return
	}

	// Students can only view their own payments.
	if !isStaffRole(ctx, capManageFinance) {
		studentID, err := server.getStudentIDFromUser(ctx)
		if err != nil || payment.StudentID != studentID {
			ctx.JSON(http.StatusNotFound, gin.H{"error": "payment not found for this reference"})
			return
		}
	}

	ctx.JSON(http.StatusOK, payment)
}

// confirmMyPaymentByReference POST /payments/confirm?reference=XXX
//
// The Paystack webhook is the authoritative way payments get marked
// completed, but it can't reach localhost during development and, even in
// production, can be delayed or occasionally dropped — leaving a payment
// stuck "pending" even though the student was already sent back from a
// successful Paystack checkout. This endpoint lets the student's own
// browser redirect trigger the same completion path: it re-verifies the
// reference directly against Paystack (never trusting the client's say-so)
// and applies the exact same completion logic the webhook uses.
func (server *Server) confirmMyPaymentByReference(ctx *gin.Context) {
	var q getPaymentByReferenceQuery
	if err := ctx.ShouldBindQuery(&q); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "reference is required"})
		return
	}

	existing, err := server.store.GetPaymentByReference(ctx, &q.Reference)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "payment not found for this reference"})
		return
	}

	studentID, err := server.getStudentIDFromUser(ctx)
	if err != nil || existing.StudentID != studentID {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "payment not found for this reference"})
		return
	}

	if string(existing.Status) != "completed" {
		paystackClient := payment.NewPaystackClient(server.config.PaystackSecretKey, server.config.PaystackPublicKey)
		psResp, err := paystackClient.VerifyPayment(q.Reference)
		if err != nil {
			// Paystack API unreachable (network, timeout, etc.). Instead of a
			// hard error that shows "Payment Verification Issue" to the student,
			// fall through and return the existing payment record so the
			// frontend can show "pending" with a retry option. The webhook or a
			// subsequent retry will complete the payment once Paystack is
			// reachable again.
			log.Printf("[payment-confirm] Paystack verify failed for %s, returning existing record: %v", q.Reference, err)
		} else if psResp.Data.Status == "success" {
			if _, err := server.completePaymentsForReference(ctx, q.Reference, psResp.Data.Amount); err != nil {
				// Amount mismatch or DB error — log it but still return the
				// payment record so the student sees "pending" rather than a
				// cryptic error. The webhook will reconcile correctly.
				log.Printf("[payment-confirm] completePaymentsForReference failed for %s: %v", q.Reference, err)
			}
		}
	}

	updated, err := server.store.GetPaymentByReference(ctx, &q.Reference)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "payment not found for this reference"})
		return
	}

	ctx.JSON(http.StatusOK, updated)
}

// listDefaulters GET /payments/defaulters
func (server *Server) listDefaulters(ctx *gin.Context) {
	defaulters, err := server.store.ListDefaultersByLevel(ctx)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, defaulters)
}
