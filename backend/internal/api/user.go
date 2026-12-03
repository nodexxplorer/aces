package api

import (
	"errors"
	"net/http"
	"strings"

	db "github.com/aces/backend/internal/db/sql"
	"github.com/aces/backend/internal/service"
	"github.com/aces/backend/internal/util"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type createUserRequest struct {
	Email          string  `json:"email" binding:"required,email"`
	Password       string  `json:"password" binding:"required,min=6,max=72"`
	Role           string  `json:"role" binding:"required,oneof=hod admin lecturer class_rep student bursar_dept bursar_class exam_officer"`
	FirstName      string  `json:"first_name" binding:"required,min=1,max=255"`
	LastName       string  `json:"last_name" binding:"required,min=1,max=255"`
	Phone          *string `json:"phone" binding:"omitempty,max=20"`
	AvatarUrl      *string `json:"avatar_url" binding:"omitempty,url"`
	CreatedByHodID string  `json:"created_by_hod_id" binding:"omitempty,uuid"`
}

func (server *Server) createUser(ctx *gin.Context) {
	var req createUserRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	if blockedPrivilegedRoleGrant(ctx, req.Role) {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "you cannot create a user with hod or admin/delegated_admin role"})
		return
	}

	// Only HOD can set created_by_hod_id
	if req.CreatedByHodID != "" {
		hodID, err := uuid.Parse(req.CreatedByHodID)
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid created_by_hod_id, must be a valid UUID"})
			return
		}
		_ = pgtype.UUID{Bytes: hodID, Valid: true}
	}

	user, err := server.users.Create(ctx, service.CreateUserInput{
		Email:     req.Email,
		Password:  req.Password,
		Role:      req.Role,
		FirstName: req.FirstName,
		LastName:  req.LastName,
		Phone:     req.Phone,
		AvatarURL: req.AvatarUrl,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{"data": toUserResponse(user, false)})
}

func (server *Server) getUser(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	user, err := server.users.GetByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		// Unknown id, or one that belongs to another department (row-level security).
		ctx.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	resp := toUserResponse(user, false)

	// Fetch student-specific and extra profile data if available
	queries, ok := server.store.(*db.Queries)
	if ok {
		student, studentErr := queries.GetStudentByUserIDFull(ctx, id)
		if studentErr == nil {
			resp.MatricNumber = student.MatricNumber
			level := int(student.Level)
			resp.Level = &level
			resp.EntryYear = student.EntryYear
			resp.AdmissionMode = student.AdmissionMode
			resp.YearAdmitted = student.YearAdmitted
			if student.Cgpa.Valid {
				if f, err := student.Cgpa.Float64Value(); err == nil {
					cgpaVal := f.Float64
					resp.CGPA = &cgpaVal
				}
			}
			if student.AcademicStanding != nil {
				standing := string(*student.AcademicStanding)
				resp.AcademicStanding = &standing
			}
			resp.OnboardingCompleted = student.OnboardingCompleted
		}

		extra, extraErr := queries.GetUserExtraFields(ctx, id)
		if extraErr == nil {
			resp.DateOfBirth = extra.DateOfBirth
			resp.EmergencyContactName = extra.EmergencyContactName
			resp.EmergencyContactPhone = extra.EmergencyContactPhone
			resp.HomeAddress = extra.HomeAddress
		}
	}

	ctx.JSON(http.StatusOK, gin.H{"data": resp})
}

type listUsersRequest struct {
	PageID   int32  `form:"page_id" binding:"required,min=1"`
	PageSize int32  `form:"page_size" binding:"required,min=5,max=500"`
	Role     string `form:"role"`
	Search   string `form:"search"`
}

func (server *Server) listUsers(ctx *gin.Context) {
	var req listUsersRequest
	if err := ctx.ShouldBindQuery(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	offset := (req.PageID - 1) * req.PageSize

	users, err := server.users.ListUsersWithStudents(ctx, req.PageSize, offset, req.Role, req.Search)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	resp := make([]userResponse, 0, len(users))
	for _, u := range users {
		role := string(u.Role)
		if role == "admin" {
			role = "delegated_admin"
		} else if role == "bursar_dept" {
			role = "dept_bursar"
		} else if role == "bursar_class" {
			role = "class_bursar"
		}

		createdAt := ""
		if u.CreatedAt != nil {
			createdAt = *u.CreatedAt
		}

		ur := userResponse{
			ID:             u.ID.String(),
			Email:          u.Email,
			FirstName:      u.FirstName,
			LastName:       u.LastName,
			FullName:       u.FullName,
			MiddleName:     u.MiddleName,
			Phone:          u.Phone,
			Avatar:         u.AvatarUrl,
			Roles:          holderRoles(role, u.AllRoles),
			ActiveRole:     role,
			Role:           role,
			IsApproved:     u.IsApproved,
			IsActive:       u.IsActive,
			ApprovalStatus: "pending",
			CreatedAt:      createdAt,
			MatricNumber:   u.MatricNumber,
			Level:          intPtrFromInt32(u.Level),
			AllRoles:       strings.Split(u.AllRoles, ","),
		}
		if u.IsApproved {
			ur.ApprovalStatus = "approved"
		}

		resp = append(resp, ur)
	}

	ctx.JSON(http.StatusOK, gin.H{"data": resp})
}

func intPtrFromInt32(p *int32) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}

type updateUserRequest struct {
	FirstName       *string `json:"first_name"`
	FirstNameCamel  *string `json:"firstName"`
	LastName        *string `json:"last_name"`
	LastNameCamel   *string `json:"lastName"`
	FullName        *string `json:"fullName"`
	FullNameSnake   *string `json:"full_name"`
	Phone           *string `json:"phone"`
	AvatarUrl       *string `json:"avatar_url"`
	AvatarUrlCamel  *string `json:"avatarUrl"`
	IsActive        *bool   `json:"is_active"`
	IsActiveCamel   *bool   `json:"isActive"`
	Email           *string `json:"email"`
	Role            *string `json:"role"`
	// Student-specific fields
	DateOfBirth          *string `json:"dateOfBirth"`
	DateOfBirthSnake     *string `json:"date_of_birth"`
	MatricNumber         *string `json:"matricNumber"`
	MatricNumberSnake    *string `json:"matric_number"`
	Level                *string `json:"level"`
	AdmissionMode        *string `json:"admissionMode"`
	AdmissionModeSnake   *string `json:"admission_mode"`
	YearAdmitted         *string `json:"yearAdmitted"`
	YearAdmittedSnake    *string `json:"year_admitted"`
	// Extra profile fields
	EmergencyContactName      *string `json:"emergencyContactName"`
	EmergencyContactNameSnake *string `json:"emergency_contact_name"`
	EmergencyContactPhone      *string `json:"emergencyContactPhone"`
	EmergencyContactPhoneSnake *string `json:"emergency_contact_phone"`
	HomeAddress               *string `json:"homeAddress"`
	HomeAddressSnake          *string `json:"home_address"`
}

func (server *Server) updateUser(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	var req updateUserRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "internal server error"})
		return
	}

	var firstName *string
	if req.FirstName != nil {
		firstName = req.FirstName
	} else if req.FirstNameCamel != nil {
		firstName = req.FirstNameCamel
	}

	var lastName *string
	if req.LastName != nil {
		lastName = req.LastName
	} else if req.LastNameCamel != nil {
		lastName = req.LastNameCamel
	}

	fn := req.FullName
	if fn == nil {
		fn = req.FullNameSnake
	}
	if fn != nil && *fn != "" {
		parts := strings.SplitN(strings.TrimSpace(*fn), " ", 2)
		f := parts[0]
		firstName = &f
		if len(parts) > 1 {
			l := parts[1]
			lastName = &l
		} else {
			empty := ""
			lastName = &empty
		}
	}

	var avatarUrl *string
	if req.AvatarUrl != nil {
		avatarUrl = req.AvatarUrl
	} else if req.AvatarUrlCamel != nil {
		avatarUrl = req.AvatarUrlCamel
	}

	var isActive *bool
	if req.IsActive != nil {
		isActive = req.IsActive
	} else if req.IsActiveCamel != nil {
		isActive = req.IsActiveCamel
	}

	input := service.UpdateUserPartialInput{
		FirstName: firstName,
		LastName:  lastName,
		Phone:     req.Phone,
		AvatarURL: avatarUrl,
		IsActive:  isActive,
	}

	if req.Email != nil {
		input.Email = req.Email
	}
	if req.Role != nil {
		// req.Role is a display-facing name (e.g. "delegated_admin",
		// "dept_bursar") when it round-trips from GET /users/:id — must be
		// mapped back to the raw DB enum value before writing it.
		dbRole := service.ParseRoleNameReverse(*req.Role)
		if blockedPrivilegedRoleGrant(ctx, dbRole) {
			ctx.JSON(http.StatusForbidden, gin.H{"error": "you cannot set hod or admin/delegated_admin role"})
			return
		}
		input.Role = &dbRole
	}

	user, err := server.users.UpdatePartial(ctx, id, input)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}
	if req.Role != nil {
		if err := server.dropGrantIfNoAdminRole(ctx, id); err != nil {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}
	}

	queries, ok := server.store.(*db.Queries)
	if ok {
		// Update extra profile fields (date_of_birth, emergency_contact, home_address)
		dob := req.DateOfBirth
		if dob == nil {
			dob = req.DateOfBirthSnake
		}
		emergencyName := req.EmergencyContactName
		if emergencyName == nil {
			emergencyName = req.EmergencyContactNameSnake
		}
		emergencyPhone := req.EmergencyContactPhone
		if emergencyPhone == nil {
			emergencyPhone = req.EmergencyContactPhoneSnake
		}
		homeAddr := req.HomeAddress
		if homeAddr == nil {
			homeAddr = req.HomeAddressSnake
		}
		if dob != nil || emergencyName != nil || emergencyPhone != nil || homeAddr != nil {
			_ = queries.UpdateUserExtraFields(ctx, id, dob, emergencyName, emergencyPhone, homeAddr)
		}

		// Update student-specific fields if user is a student
		matric := req.MatricNumber
		if matric == nil {
			matric = req.MatricNumberSnake
		}
		level := req.Level
		admMode := req.AdmissionMode
		if admMode == nil {
			admMode = req.AdmissionModeSnake
		}
		yearAdm := req.YearAdmitted
		if yearAdm == nil {
			yearAdm = req.YearAdmittedSnake
		}
		if matric != nil || level != nil || admMode != nil || yearAdm != nil {
			_ = queries.UpdateStudentFieldsByAdmin(ctx, id, matric, level, admMode, yearAdm)
		}
	}

	// Build enhanced response
	resp := toUserResponse(user, false)

	// Re-fetch student and extra data for the response
	if ok {
		if string(user.Role) == "student" {
			student, studentErr := queries.GetStudentByUserIDFull(ctx, id)
			if studentErr == nil {
				resp.MatricNumber = student.MatricNumber
				level := int(student.Level)
				resp.Level = &level
				resp.EntryYear = student.EntryYear
				resp.AdmissionMode = student.AdmissionMode
				resp.YearAdmitted = student.YearAdmitted
			if student.Cgpa.Valid {
				if f, err := student.Cgpa.Float64Value(); err == nil {
					cgpaVal := f.Float64
					resp.CGPA = &cgpaVal
				}
			}
			standing := string(*student.AcademicStanding)
			resp.AcademicStanding = &standing
		}
		}
		extra, extraErr := queries.GetUserExtraFields(ctx, id)
		if extraErr == nil {
			resp.DateOfBirth = extra.DateOfBirth
			resp.EmergencyContactName = extra.EmergencyContactName
			resp.EmergencyContactPhone = extra.EmergencyContactPhone
			resp.HomeAddress = extra.HomeAddress
		}
	}

	ctx.JSON(http.StatusOK, gin.H{"data": resp})
}

// updateMe PATCH /users/me — self-service profile update (safe fields only).
// Any authenticated user can update their own first_name, last_name, phone, and avatar_url.
// role, email, is_active are never accepted here — those require admin via PUT /:id.
func (server *Server) updateMe(ctx *gin.Context) {
	callerID := getUserID(ctx)
	if callerID == uuid.Nil {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var req struct {
		FirstName      *string `json:"first_name"`
		FirstNameCamel *string `json:"firstName"`
		LastName       *string `json:"last_name"`
		LastNameCamel  *string `json:"lastName"`
		Phone          *string `json:"phone"`
		AvatarUrl      *string `json:"avatar_url"`
		AvatarUrlCamel *string `json:"avatarUrl"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	var firstName *string
	if req.FirstName != nil {
		firstName = req.FirstName
	} else if req.FirstNameCamel != nil {
		firstName = req.FirstNameCamel
	}
	var lastName *string
	if req.LastName != nil {
		lastName = req.LastName
	} else if req.LastNameCamel != nil {
		lastName = req.LastNameCamel
	}
	var avatarUrl *string
	if req.AvatarUrl != nil {
		avatarUrl = req.AvatarUrl
	} else if req.AvatarUrlCamel != nil {
		avatarUrl = req.AvatarUrlCamel
	}

	user, err := server.users.UpdatePartial(ctx, callerID, service.UpdateUserPartialInput{
		FirstName: firstName,
		LastName:  lastName,
		Phone:     req.Phone,
		AvatarURL: avatarUrl,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{"data": toUserResponse(user, false)})
}

func (server *Server) deleteUser(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	// A delegated_admin must never be able to delete an hod/admin account —
	// same tier check used to stop them granting those roles in the first
	// place (see roles.go); deleting the account is strictly worse.
	if target, terr := server.store.GetUser(ctx, id); terr == nil {
		if blockedPrivilegedRoleGrant(ctx, string(target.Role)) {
			ctx.JSON(http.StatusForbidden, gin.H{"error": "you cannot delete an hod or admin/delegated_admin account"})
			return
		}
	}

	// Use hard delete with cascade
	queries, ok := server.store.(*db.Queries)
	if ok {
		err = queries.DeleteUserHard(ctx, id)
	} else {
		err = server.users.Delete(ctx, id)
	}
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{"status": "user deleted"})
}

type deleteMeRequest struct {
	Password string  `json:"password" binding:"required"`
	Reason   *string `json:"reason"`
}

// deleteMe DELETE /users/me — self-service account deletion.
// Requires confirmation of current password to prevent accidental or malicious deletion.
func (server *Server) deleteMe(ctx *gin.Context) {
	callerID := getUserID(ctx)
	if callerID == uuid.Nil {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var req deleteMeRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "password is required to delete your account"})
		return
	}

	target, err := server.store.GetUser(ctx, callerID)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	if target.Role == "hod" {
		ctx.JSON(http.StatusForbidden, gin.H{"error": "HOD accounts cannot be self-deleted. Transfer the HOD role first."})
		return
	}

	if err := util.CheckPassword(req.Password, target.PasswordHash); err != nil {
		ctx.JSON(http.StatusUnauthorized, gin.H{"error": "incorrect password"})
		return
	}

	queries, ok := server.store.(*db.Queries)
	if ok {
		err = queries.DeleteUserHard(ctx, callerID)
	} else {
		err = server.users.Delete(ctx, callerID)
	}
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete account"})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{"status": "account deleted"})
}

// holderRoles lists a user's roles for the directory: the primary role, then each active extra role, as display names
// and without duplicates. The directory filters by this list, so an extra role (e.g. class_rep) must appear in it.
func holderRoles(primary string, allRoles string) []string {
	out := []string{primary}
	seen := map[string]bool{primary: true}
	for _, raw := range strings.Split(allRoles, ",") {
		name := service.ParseRoleName(strings.TrimSpace(raw))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}
