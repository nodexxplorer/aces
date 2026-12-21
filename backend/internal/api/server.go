package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/aces/backend/internal/auth"
	"github.com/aces/backend/internal/cache"
	"github.com/aces/backend/internal/config"
	"github.com/aces/backend/internal/connectmedia"
	db "github.com/aces/backend/internal/db/sql"
	"github.com/aces/backend/internal/email"
	"github.com/aces/backend/internal/middleware"
	"github.com/aces/backend/internal/push"
	"github.com/aces/backend/internal/service"
	"github.com/aces/backend/internal/storage"
	"github.com/aces/backend/internal/tenant"
	"github.com/aces/backend/internal/uploads"
	"github.com/aces/backend/internal/ws"
	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func corsMiddleware(allowedOrigins []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.Request.Header.Get("Origin")

		if origin != "" {
			trimmedOrigin := strings.TrimSuffix(strings.TrimSpace(origin), "/")
			matched := false
			for _, allowed := range allowedOrigins {
				// No "*" match-anything path, deliberately — this middleware
				// reflects the caller's Origin with Access-Control-Allow-
				// Credentials: true, so a wildcard here would mean full
				// credentialed cross-origin access for every user the moment
				// ALLOWED_ORIGINS=* was ever set, e.g. mid-debugging.
				trimmedAllowed := strings.TrimSuffix(strings.TrimSpace(allowed), "/")
				if strings.EqualFold(trimmedOrigin, trimmedAllowed) {
					matched = true
					break
				}
			}

			if matched {
				c.Header("Access-Control-Allow-Origin", origin)
			}
		}

		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")

		reqHeaders := c.Request.Header.Get("Access-Control-Request-Headers")
		if reqHeaders != "" {
			c.Header("Access-Control-Allow-Headers", reqHeaders)
		} else {
			c.Header("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization, X-Requested-With")
		}

		c.Header("Access-Control-Allow-Credentials", "true")
		c.Header("Access-Control-Max-Age", "86400")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}

		c.Next()
	}
}

type Server struct {
	store        db.Querier
	dbPool       *tenant.DB
	tenants      *tenant.Manager
	router       *gin.Engine
	tokenManager *auth.TokenManager
	config       *config.Config

	auth              *service.AuthService
	users             *service.UserService
	students          *service.StudentService
	courses           *service.CourseService
	results           *service.ResultService
	sessions          *service.SessionService
	semesters         *service.SemesterService
	complaints        *service.ComplaintService
	announcements     *service.AnnouncementService
	notifications     *service.NotificationService
	notificationsFull *service.NotificationServiceFull
	analytics         *service.AnalyticsService
	cgpa              *service.CGPAService
	roles             *service.RoleService
	campusConnect     *service.CampusConnectService
	alumni            *service.AlumniService
	ai                *service.AIService
	wallpapers        *service.WallpaperService
	wsHub             *ws.Hub
	storage           *storage.LocalStorage
	uploads           *uploads.Signer
	redisCache        *cache.RedisCache
	emailSender       email.EmailSender
}

// NewServer wires the services. store must be built on tenants.DB(), so every
// query runs against the department bound to its context.
func NewServer(store *db.Queries, tenants *tenant.Manager, cfg *config.Config) *Server {
	tm := auth.NewTokenManager(cfg.JWTSecret, cfg.JWTAccessDuration, cfg.JWTRefreshDuration)
	hub := ws.NewHub()
	go hub.Run()

	emailSender := email.NewSMTPSender(
		cfg.SMTPHost,
		cfg.SMTPPort,
		cfg.SMTPUsername,
		cfg.SMTPPassword,
		cfg.SMTPFrom,
		cfg.SMTPMock,
	)
	pushSender := push.NewExpoPushSender(cfg.PushMock)

	server := &Server{
		store:        store,
		dbPool:       tenants.DB(),
		tenants:      tenants,
		tokenManager: tm,
		config:       cfg,

		auth:              service.NewAuthService(store),
		users:             service.NewUserService(store),
		students:          service.NewStudentService(store),
		courses:           service.NewCourseService(store),
		results:           service.NewResultService(store),
		sessions:          service.NewSessionService(store),
		semesters:         service.NewSemesterService(store),
		complaints:        service.NewComplaintService(store),
		announcements:     service.NewAnnouncementService(store),
		notifications:     service.NewNotificationService(store),
		notificationsFull: service.NewNotificationServiceFull(store, hub, emailSender, pushSender, cfg.FrontendPublicURL, tenantDirectory(tenants), cfg.APIPublicURL),
		analytics:         service.NewAnalyticsService(store),
		cgpa:              service.NewCGPAService(store),
		roles:             service.NewRoleService(store),
		campusConnect:     service.NewCampusConnectService(store),
		alumni:            service.NewAlumniService(store),
		ai:                service.NewAIService(store, cfg),
		wallpapers:        service.NewWallpaperService(cfg.GeminiApiKey, cfg.GeminiImageModel),
		wsHub:             hub,
		emailSender:       emailSender,
	}

	server.notificationsFull.SetWebPush(&push.WebSender{PublicKey: cfg.VAPIDPublicKey, PrivateKey: cfg.VAPIDPrivateKey, Subject: cfg.VAPIDSubject, Mock: cfg.PushMock})
	// Initialize local storage
	ls, _ := storage.NewLocalStorage(cfg.StorageLocalPath)
	server.storage = ls

	// Links to stored files are signed with a key derived from JWT_SECRET.
	signer, err := uploads.NewSigner(cfg.JWTSecret, cfg.UploadLinkTTL)
	if err != nil {
		log.Fatalf("upload links: %v", err)
	}
	server.uploads = signer

	hub.PersistChat = func(tenantID, from, to uuid.UUID, content string) (json.RawMessage, error) {
		ctx, cancel, err := server.socketContext(tenantID)
		if err != nil {
			return nil, err
		}
		defer cancel()
		data, _, err := server.connectMedia().Send(ctx, from, connectmedia.Target{Kind: "dm", ID: to}, connectmedia.SendRequest{Content: content})
		return data, err
	}
	hub.PersistGroupChat = func(tenantID, from, groupID uuid.UUID, content string) (json.RawMessage, error) {
		ctx, cancel, err := server.socketContext(tenantID)
		if err != nil {
			return nil, err
		}
		defer cancel()
		data, _, err := server.connectMedia().Send(ctx, from, connectmedia.Target{Kind: "group", ID: groupID}, connectmedia.SendRequest{Content: content})
		return data, err
	}

	hub.GroupRecipients = func(tenantID, groupID uuid.UUID) ([]uuid.UUID, error) {
		ctx, cancel, err := server.socketContext(tenantID)
		if err != nil {
			return nil, err
		}
		defer cancel()
		return server.currentConnectMembers(ctx, groupID)
	}
	// Redis shares the rate-limit counts between server instances. Connections
	// are opened lazily on demand when requests arrive.
	if cfg.RedisAddress != "" {
		server.redisCache = cache.NewRedisCache(cfg.RedisAddress, cfg.RedisPassword)
		log.Printf("[startup] rate limits configured with Redis at %s", cfg.RedisAddress)
	}

	router := newEngine()
	router.Use(gin.Recovery())
	router.Use(gzip.Gzip(gzip.DefaultCompression))
	router.Use(middleware.RequestID())
	router.Use(middleware.ResponseNormalizer())
	router.Use(middleware.SignUploadLinks(signer))
	router.Use(middleware.RequestLogger())
	router.Use(corsMiddleware(cfg.AllowedOrigins))
	var globalLimit, classroomLimit gin.HandlerFunc
	if server.redisCache != nil {
		globalLimit = middleware.RedisRateLimit(server.redisCache, "global", 100, time.Minute)
		classroomLimit = middleware.RedisRateLimit(server.redisCache, "attendance-network", 3000, time.Minute)
	} else {
		globalLimit = middleware.RateLimit(100, time.Minute)
		classroomLimit = middleware.RateLimit(3000, time.Minute)
	}
	router.Use(func(ctx *gin.Context) {
		if strings.HasPrefix(ctx.Request.URL.Path, "/api/v1/verified-attendance/") {
			classroomLimit(ctx)
		} else {
			globalLimit(ctx)
		}
	})
	router.Use(middleware.BodySizeLimit(10 << 20))
	router.Use(middleware.CSRFProtect())
	router.MaxMultipartMemory = 32 << 20

	// Stored files, served only with a link signed by SignUploadLinks.
	server.registerUploadRoutes(router)

	// Per-route rate limiters: prefer Redis, fall back to in-memory
	var rl, authRL, wallpaperRL gin.HandlerFunc
	if server.redisCache != nil {
		rl = middleware.RedisRateLimit(server.redisCache, "route", 10, time.Minute)
		authRL = middleware.RedisRateLimit(server.redisCache, "auth", 60, time.Minute)
		wallpaperRL = middleware.RedisRateLimit(server.redisCache, "wallpaper", 5, time.Hour)
	} else {
		rl = middleware.RateLimit(10, time.Minute)
		authRL = middleware.RateLimit(60, time.Minute)
		wallpaperRL = middleware.RateLimit(5, time.Hour)
	}

	router.GET("/health", server.healthCheck)

	v1 := router.Group("/api/v1")

	internalCron := v1.Group("/internal/cron")
	internalCron.Use(server.requireInternalCronAuth())
	{
		internalCron.POST("/reminders", server.triggerRemindersCron)
		internalCron.POST("/birthdays", server.triggerBirthdaysCron)
		internalCron.POST("/all", server.triggerAllCron)
		internalCron.POST("/notifications", server.triggerNotificationDelivery)
	}

	authProtected := v1.Group("/auth")
	authProtected.Use(middleware.JWTAuth(tm), middleware.TenantScope(tenants))
	{
		authProtected.GET("/me", server.getMe)
		authProtected.POST("/logout", server.logout)
		authProtected.POST("/onboarding", server.studentOnboarding)
		authProtected.POST("/change-password", server.changePassword)
	}

	// Public list of departments for the sign-in and sign-up pages.
	v1.GET("/tenants", authRL, server.listTenants)
	v1.GET("/tenants/:slug/logo", authRL, server.tenantLogo)

	// Creates a sign-in wallpaper from a short description. Public, because the
	// sign-in page comes before login; each caller is limited, since every call
	// spends the server's Gemini key.
	v1.POST("/wallpapers/generate", wallpaperRL, server.generateWallpaper)

	v1.GET("/auth/modools/login", server.modoolsLogin)
	v1.GET("/auth/modools/callback", server.modoolsCallback)
	v1.GET("/auth/modools/status", server.modoolsStatus)
	v1.POST("/auth/modools/exchange", authRL, server.modoolsExchange)

	authPublic := v1.Group("/auth")
	{
		authPublic.POST("/signup/student", rl, server.studentSignup)
		authPublic.POST("/signup/lecturer", rl, server.lecturerSignup)
		authPublic.POST("/login", authRL, server.login)
		authPublic.POST("/refresh", authRL, server.refreshToken)
		authPublic.POST("/request-otp", authRL, server.requestPasswordReset)
		authPublic.POST("/verify-otp", authRL, server.verifyPasswordResetOTP)
		authPublic.POST("/reset-with-otp", authRL, server.resetPasswordWithOTP)
		authPublic.POST("/invitations/inspect", rl, server.inspectAccessInvitation)
		authPublic.POST("/invitations/accept", rl, server.acceptAccessInvitation)
	}

	v1.POST("/payments/webhook/paystack", server.handlePaystackWebhook)

	v1.GET("/calendar/feed/:token", server.getCalendarFeed)

	v1.GET("/notifications/unsubscribe/:token", server.unsubscribeFromEmails)

	api := v1.Group("")
	api.Use(middleware.JWTAuth(tm), middleware.TenantScope(tenants))
	// Loads a delegated admin's grant once per request, so every admin-tier check
	// below reads the same grant (see admin_grants.go).
	api.Use(server.loadAdminGrant)

	api.Use(server.RequireStudentOnboarded)

	// The service rechecks live role/grant authority for every invitation action.
	api.GET("/invitations", server.listAccessInvitations)
	api.POST("/invitations", rl, server.createAccessInvitation)
	api.POST("/invitations/:id/:action", rl, server.actOnAccessInvitation)
	api.GET("/invitations/:id/events", server.accessInvitationHistory)

	api.GET("/tenants/email-settings", requireCapability(capManageSettings, "hod"), server.getTenantEmailSettings)
	api.PUT("/tenants/email-settings", requireCapability(capManageSettings, "hod"), server.updateTenantEmailSettings)

	api.GET("/ws", server.handleWebSocket)

	sessions := api.Group("/sessions")
	{
		sessions.POST("", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.createSession)
		sessions.GET("", server.listSessions)
		sessions.GET("/:id", server.getSession)
		sessions.PUT("/:id", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.updateSession)
		sessions.DELETE("/:id", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.deleteSession)
	}

	// ── Session roll-over: HOD/admin-confirmed batch level promotion ──
	rollover := api.Group("/session-rollover")
	{
		rollover.POST("/prepare", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.prepareLevelPromotion)
		rollover.GET("/:sessionId", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.listLevelPromotions)
		rollover.PATCH("/:sessionId/promotions/:id", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.flipLevelPromotion)
		rollover.POST("/:sessionId/confirm", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.confirmLevelPromotion)
	}

	semesters := api.Group("/semesters")
	{
		semesters.POST("", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.createSemester)
		semesters.GET("/session/:session_id", server.listSessionSemesters)
		semesters.GET("/:id", server.getSemester)
		semesters.PUT("/:id", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.updateSemester)
		semesters.DELETE("/:id", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.deleteSemester)
	}

	staff := api.Group("/staff")
	{
		staff.POST("", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.createStaff)
		staff.GET("", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listStaff)
		staff.GET("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.getStaff)
		staff.GET("/user/:user_id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.getStaffByUserID)
		staff.PUT("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.updateStaff)
		staff.DELETE("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.deleteStaff)
	}

	users := api.Group("/users")
	{
		users.POST("", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.createUser)
		users.GET("", requireCapability(capManageUsers, "hod", "admin", "delegated_admin", "exam_officer"), server.listUsers)
		users.GET("/pending-approvals", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listPendingApprovals)
		users.PATCH("/me", server.updateMe)
		users.DELETE("/me", server.deleteMe)
		users.GET("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.getUser)
		users.PUT("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.updateUser)
		users.POST("/:id/approve", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.approveSignup)
		users.POST("/:id/reject", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.rejectSignup)
		users.DELETE("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.deleteUser)
	}

	// Student profile editing
	profileEdit := api.Group("/profile-edit")
	{
		profileEdit.PUT("/basic-info", middleware.RequireRoles("student", "hod", "admin", "delegated_admin", "lecturer", "class_rep", "dept_bursar", "class_bursar", "alumni"), server.updateStudentBasicInfo)
		profileEdit.POST("/photo", middleware.RequireRoles("student", "hod", "admin", "delegated_admin", "lecturer", "class_rep", "dept_bursar", "class_bursar", "alumni"), server.uploadProfilePhoto)
		profileEdit.GET("/documents", middleware.RequireRoles("student"), server.listStudentDocuments)
		profileEdit.POST("/documents", middleware.RequireRoles("student"), server.uploadStudentDocument)
	}

	// HOD student management
	hodStudents := api.Group("/hod/students")
	{
		hodStudents.GET("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.getStudentFullProfile)
		hodStudents.PUT("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.hodEditStudent)
		hodStudents.GET("/:id/audit-logs", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.getStudentAuditLogs)
		hodStudents.POST("/bulk-update", middleware.RequireRoles("hod"), server.bulkUpdateStudents)
	}

	// Document management (HOD)
	documents := api.Group("/documents")
	{
		documents.GET("/pending", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listPendingDocuments)
		documents.POST("/:id/verify", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.verifyDocument)
		documents.POST("/:id/reject", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.rejectDocument)
	}

	// Audit logs
	auditLogs := api.Group("/audit-logs")
	{
		auditLogs.GET("", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.getAllAuditLogs)
	}

	approvals := api.Group("/approvals")
	{
		approvals.GET("/pending", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listPendingApprovals)
		approvals.GET("/status", server.getApprovalStatus)
		approvals.POST("/:id/approve", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.approveSignup)
		approvals.POST("/:id/reject", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.rejectSignup)
	}

	cgpa := api.Group("/cgpa")
	{
		cgpa.GET("/calculate/:studentId", server.calculateCgpa)
		cgpa.GET("/settings", server.getCgpaSettings)
		cgpa.PUT("/settings", requireCapability(capManageResults, "hod", "admin", "delegated_admin"), server.updateCgpaSettings)
		cgpa.GET("/my-results", middleware.RequireRoles("student"), server.getMyApprovedResults)
		cgpa.POST("/simulate", middleware.RequireRoles("student"), server.simulateCgpa)
	}

	api.POST("/students", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.createStudent)

	calendarSync := api.Group("/calendar")
	{
		calendarSync.GET("/token", server.getCalendarToken)
		calendarSync.POST("/token/regenerate", server.regenerateCalendarToken)
	}

	// V2 is isolated from legacy attendance; service authorization is live and
	// course-scoped, not based on the active-role selection in a client.
	verified := api.Group("/verified-attendance")
	verified.Use(func(ctx *gin.Context) { ctx.Header("Cache-Control", "no-store"); ctx.Next() })
	actorKey := func(ctx *gin.Context) string {
		t, ok := tenant.IDFrom(ctx.Request.Context())
		if !ok || getUserID(ctx) == uuid.Nil {
			return ""
		}
		return t.String() + ":" + getUserID(ctx).String()
	}
	attendanceReadLimit := middleware.KeyedRateLimit(server.redisCache, "attendance-read", 120, time.Minute, actorKey)
	attendanceWriteLimit := middleware.KeyedRateLimit(server.redisCache, "attendance-write", 30, time.Minute, actorKey)
	verified.Use(func(ctx *gin.Context) {
		if ctx.Request.Method == http.MethodGet {
			attendanceReadLimit(ctx)
		} else {
			attendanceWriteLimit(ctx)
		}
	})

	verified.GET("/catalog", middleware.CacheControl(60*time.Second), server.attendanceCatalogV2)
	verified.GET("/sessions", middleware.CacheControl(15*time.Second), server.attendanceSessionsV2)
	verified.POST("/sessions", server.attendanceCreateV2)
	verified.GET("/sessions/:id", server.attendanceDetailV2)
	verified.GET("/sessions/:id/code", server.attendanceCodeV2)
	verified.POST("/sessions/:id/:action", server.attendanceActionV2)
	verified.GET("/courses/:course/:semester/:report", server.attendanceEligibilityV2)
	verified.POST("/courses/:course/:semester/snapshots", server.attendanceEligibilityV2)

	attendance := api.Group("/attendance")
	{
		attendance.POST("", requireCapability(capManageCourses, "class_rep", "hod", "delegated_admin"), server.createAttendanceSheet)
		attendance.GET("/registered-students/:course_id", server.getRegisteredStudentsForAttendance)
		attendance.POST("/sessions/:id/submit", requireCapability(capManageCourses, "class_rep", "hod", "delegated_admin"), server.submitAttendanceSession)
		attendance.GET("/sessions/:id/pdf", requireCapability(capManageCourses, "class_rep", "lecturer", "hod", "admin", "delegated_admin"), server.downloadAttendancePDF)
		attendance.POST("/sessions/:id/review", requireCapability(capManageCourses, "lecturer", "hod", "admin"), server.reviewAttendanceSession)
		attendance.GET("/course", requireCapability(capManageCourses, "lecturer", "hod", "admin", "delegated_admin", "class_rep"), server.listCourseAttendanceSheets)
		attendance.GET("/student", server.listStudentAttendance)
		attendance.GET("/summary", server.getAttendanceSummary)
		attendance.GET("/my-overview", middleware.RequireRoles("student"), middleware.CacheControl(30*time.Second), server.getStudentAttendanceOverview)
		attendance.GET("/my-courses/:course_id", middleware.RequireRoles("student"), middleware.CacheControl(30*time.Second), server.getStudentCourseAttendanceDetail)
		attendance.GET("/:id", server.getAttendanceSheet)
		attendance.PUT("/:id", requireCapability(capManageCourses, "class_rep", "hod", "delegated_admin"), server.updateAttendanceSheet)
		attendance.POST("/:id/finalize", requireCapability(capManageCourses, "class_rep", "hod", "delegated_admin"), server.finalizeAttendanceSheet)
		attendance.DELETE("/:id", requireCapability(capManageCourses, "class_rep", "hod", "admin", "delegated_admin"), server.deleteAttendanceSheet)
	}

	courses := api.Group("/courses")
	{
		courses.POST("", requireCapability(capManageCourses, "hod", "admin", "delegated_admin", "exam_officer"), server.createCourse)
		courses.GET("", server.listCourses)
		courses.GET("/filter", server.listCoursesByLevelAndSemester)
		courses.GET("/count", server.countCourses)
		courses.GET("/:id", server.getCourse)
		courses.GET("/:id/class-list", server.getCourseClassList)
		courses.PUT("/:id", requireCapability(capManageCourses, "hod", "admin", "delegated_admin", "exam_officer"), server.updateCourse)
		courses.DELETE("/:id", requireCapability(capManageCourses, "hod", "admin", "delegated_admin", "exam_officer"), server.deleteCourse)
	}

	assignments := api.Group("/assignments")
	{
		assignments.POST("", requireCapability(capManageResults, "lecturer", "hod", "delegated_admin"), server.createAssignment)
		assignments.GET("/course/:course_id/session/:session_id", server.listCourseAssignments)
		assignments.GET("/:id", server.getAssignment)
		assignments.PUT("/:id", requireCapability(capManageResults, "lecturer", "hod", "delegated_admin"), server.updateAssignment)
		assignments.DELETE("/:id", requireCapability(capManageResults, "lecturer", "hod", "delegated_admin"), server.deleteAssignment)
		assignments.POST("/grades", requireCapability(capManageResults, "lecturer", "hod", "delegated_admin"), server.createAssignmentGrade)
		assignments.GET("/grades/lookup", server.getAssignmentGrade)
		assignments.GET("/:id/grades", server.listAssignmentGrades)
		assignments.GET("/grades/student/:student_id", server.listStudentAssignmentGrades)
		assignments.PUT("/grades/:id", requireCapability(capManageResults, "lecturer", "hod", "delegated_admin"), server.updateAssignmentGrade)
		assignments.DELETE("/grades/:id", requireCapability(capManageResults, "lecturer", "hod", "delegated_admin"), server.deleteAssignmentGrade)
	}

	courseMaterials := api.Group("/course-materials")
	{
		courseMaterials.POST("", requireCapability(capManageCourses, "lecturer", "hod", "admin", "delegated_admin"), server.uploadCourseMaterial)
		courseMaterials.GET("/course/:course_id", server.listCourseMaterialsByCourse)
		courseMaterials.GET("/mine", requireCapability(capManageCourses, "lecturer", "hod", "admin", "delegated_admin"), server.listMyCourseMaterials)
		courseMaterials.GET("/:id/download", server.downloadCourseMaterial)
		courseMaterials.DELETE("/:id", requireCapability(capManageCourses, "lecturer", "hod", "admin", "delegated_admin"), server.deleteCourseMaterial)
	}

	courseRegistrations := api.Group("/course-registrations")
	{
		courseRegistrations.POST("", requireCapability(capManageCourses, "hod", "admin", "delegated_admin", "exam_officer"), server.createCourseRegistration)
		courseRegistrations.POST("/submit", middleware.RequireRoles("student"), server.submitRegistration)
		courseRegistrations.GET("/my-course-ids", middleware.RequireRoles("student"), server.listMyRegisteredCourseIDs)
		courseRegistrations.GET("/student/:student_id", server.listStudentCourseRegistrations)
		courseRegistrations.GET("/:id", server.getCourseRegistration)
		courseRegistrations.PUT("/:id", requireCapability(capManageCourses, "hod", "admin", "delegated_admin", "class_rep", "exam_officer"), server.updateCourseRegistration)
		courseRegistrations.DELETE("/:id", requireCapability(capManageCourses, "hod", "admin", "delegated_admin", "exam_officer"), server.deleteCourseRegistration)
		courseRegistrations.POST("/:id/courses", requireCapability(capManageCourses, "hod", "admin", "delegated_admin", "exam_officer"), server.createRegisteredCourse)
		courseRegistrations.GET("/:id/courses", server.listRegisteredCourses)
		courseRegistrations.PUT("/:id/courses/:registered_course_id", requireCapability(capManageCourses, "hod", "admin", "delegated_admin", "exam_officer"), server.updateRegisteredCourse)
		courseRegistrations.DELETE("/:id/courses/:registered_course_id", requireCapability(capManageCourses, "hod", "admin", "delegated_admin", "exam_officer"), server.deleteRegisteredCourse)
	}

	results := api.Group("/results")
	{
		results.GET("", requireCapability(capManageResults, "lecturer", "hod", "admin", "delegated_admin"), server.listAllResults)
		results.POST("", requireCapability(capManageResults, "lecturer", "hod", "delegated_admin"), server.createResult)
		results.GET("/slip", server.downloadResultSlip)
		results.GET("/:id", server.getResult)
		results.GET("/student/:student_id", server.listStudentResults)
		results.GET("/course/:course_id/session/:session_id", server.listCourseResults)
		results.PUT("/:id", requireCapability(capManageResults, "lecturer", "hod", "delegated_admin"), server.updateResult)
		results.PUT("/:id/status", requireCapability(capManageResults, "hod", "admin", "delegated_admin"), server.updateResultStatus)
		results.DELETE("/:id", requireCapability(capManageResults, "hod", "admin", "delegated_admin"), server.deleteResult)
		results.POST("/:id/audit-logs", requireCapability(capManageResults, "hod", "admin", "delegated_admin"), server.createResultAuditLog)
		results.GET("/:id/audit-logs", requireCapability(capManageResults, "hod", "admin", "delegated_admin"), server.listResultAuditLogs)
	}

	notifications := api.Group("/notifications")
	notifications.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	{
		notifications.GET("/unread-count", server.getMyUnreadCount)
		notifications.GET("/unread-by-category", server.getMyUnreadByCategory)
		notifications.GET("/me", server.listMyNotifications)
		notifications.PUT("/:id/read", server.markNotificationAsRead)
		notifications.POST("/read-all", server.markAllAsRead)
		notifications.DELETE("/:id", server.deleteNotification)
		notifications.GET("/preferences", server.getMyNotificationPreferences)
		notifications.GET("/delivery-status", server.notificationDeliveryStatus)
		notifications.PUT("/devices", server.registerNotificationDevice)
		notifications.DELETE("/devices", server.unregisterNotificationDevice)
		notifications.POST("/test", server.testNotification)
		notifications.GET("/test/:id", server.notificationTestStatus)
		notifications.PUT("/preferences", server.updateMyNotificationPreferences)
		notifications.PUT("/push-token", server.updateMyPushToken)
		notifications.POST("", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin", "class_rep"), server.createNotification)
	}

	payments := api.Group("/payments")
	{
		payments.POST("/dues", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "bursar_class", "delegated_admin"), server.createDue)
		payments.GET("/dues", server.listDues)
		payments.GET("/dues/level", server.listDuesByLevel)
		payments.GET("/dues/:id", server.getDue)
		payments.PUT("/dues/:id", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "bursar_class", "delegated_admin"), server.updateDue)
		payments.DELETE("/dues/:id", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "bursar_class", "delegated_admin"), server.deleteDue)

		payments.POST("/cart", middleware.RequireRoles("student"), server.addToCart)
		payments.GET("/cart/me", middleware.RequireRoles("student"), server.listStudentCart)
		payments.DELETE("/cart/me", middleware.RequireRoles("student"), server.clearStudentCart)
		payments.DELETE("/cart/:id", middleware.RequireRoles("student"), server.removeFromCart)

		payments.POST("/batches", middleware.RequireRoles("student"), server.createPaymentBatch)
		payments.GET("/batches/student/:student_id", server.listStudentPaymentBatches)
		payments.GET("/batches/:id", server.getPaymentBatch)
		payments.GET("/batches/:id/payments", server.listBatchPayments)
		payments.PUT("/batches/:id/status", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "bursar_class", "delegated_admin"), server.updatePaymentBatchStatus)

		payments.POST("", middleware.RequireRoles("student"), server.createPayment)
		payments.POST("/checkout", middleware.RequireRoles("student"), server.initializeCheckout)
		payments.POST("/checkout-cart", middleware.RequireRoles("student"), server.checkoutCart)
		payments.GET("/student/:student_id", server.listStudentPayments)
		payments.GET("/summary/:student_id", server.getStudentPaymentSummary)
		payments.GET("/check-paid", server.checkDuePaid)
		// Static segment — must stay registered before GET /payments/:id so
		// "receipt" isn't swallowed as an :id.
		payments.GET("/:id/receipt", server.getDuesPaymentReceipt)
		payments.GET("/my-reference", middleware.RequireRoles("student"), server.getMyPaymentByReference)
		payments.POST("/confirm", middleware.RequireRoles("student"), server.confirmMyPaymentByReference)
		payments.GET("/banks", requireCapability(capManageFinance, "hod", "delegated_admin", "admin"), server.listPaystackBanks)
		payments.POST("/resolve-account", requireCapability(capManageFinance, "hod", "delegated_admin", "admin"), server.resolvePaystackAccount)
		payments.GET("/subaccount", requireCapability(capManageFinance, "hod", "delegated_admin", "admin"), server.getSubaccount)
		payments.POST("/subaccount", requireCapability(capManageFinance, "hod", "delegated_admin", "admin"), server.setupSubaccount)
		payments.PUT("/subaccount", requireCapability(capManageFinance, "hod", "delegated_admin", "admin"), server.updateSubaccountHandler)
		payments.GET("/by-reference", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "bursar_class", "delegated_admin"), server.getPaymentByReference)
		payments.GET("/defaulters", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "bursar_class", "delegated_admin"), server.listDefaulters)
		payments.GET("/recent-verified", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "bursar_class", "delegated_admin"), server.listRecentVerifiedPayments)
		payments.GET("", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "bursar_class", "delegated_admin"), server.listAllPayments)
		payments.GET("/:id", server.getPayment)
		payments.PUT("/:id/status", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "bursar_class", "delegated_admin"), server.updatePaymentStatus)
		payments.POST("/:id/verify", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "bursar_class", "delegated_admin"), server.verifyPayment)
	}

	profileUpdates := api.Group("/profile-update-requests")
	{
		profileUpdates.POST("", middleware.RequireRoles("student"), server.createProfileUpdateRequest)
		profileUpdates.GET("/pending", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listPendingProfileUpdateRequests)
		profileUpdates.GET("/student/:student_id", server.listStudentProfileUpdateRequests)
		profileUpdates.GET("/:id", server.getProfileUpdateRequest)
		profileUpdates.PUT("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.updateProfileUpdateRequestStatus)
		profileUpdates.DELETE("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.deleteProfileUpdateRequest)
	}

	adminPermissions := api.Group("/admin-permissions")
	{
		adminPermissions.POST("", middleware.RequireRoles("hod"), server.grantAdminPermission)
		adminPermissions.GET("", middleware.RequireRoles("hod"), server.listAdminPermissions)
		adminPermissions.GET("/:user_id", middleware.RequireRoles("hod"), server.getAdminPermission)
		adminPermissions.PUT("/:user_id", middleware.RequireRoles("hod"), server.updateAdminPermission)
		adminPermissions.DELETE("/:user_id", middleware.RequireRoles("hod"), server.revokeAdminPermission)
	}

	analytics := api.Group("/analytics")
	{
		analytics.GET("/dashboard", requireCapability(capViewAnalytics, "hod", "admin", "delegated_admin"), server.getDashboardStats)
		analytics.GET("/users", requireCapability(capViewAnalytics, "hod", "admin", "delegated_admin"), server.getRecentUsers)
		analytics.GET("/activity", requireCapability(capViewAnalytics, "hod", "admin", "delegated_admin"), server.getRecentActivity)
		analytics.GET("/performance", requireCapability(capViewAnalytics, "hod", "admin", "delegated_admin"), server.getPerformanceTrend)
		analytics.GET("/overview", requireCapability(capViewAnalytics, "hod", "admin", "delegated_admin"), server.getAnalyticsOverview)
		analytics.GET("/trend", requireCapability(capViewAnalytics, "hod", "admin", "delegated_admin"), server.getAnalyticsTrend)
	}

	api.POST("/complaints", middleware.RequireRoles("student"), server.createComplaint)
	api.GET("/complaints/my", middleware.RequireRoles("student"), server.listMyComplaints)
	api.GET("/complaints", requireCapability(capManageComplaints, "hod", "admin", "delegated_admin"), server.listComplaints)
	api.GET("/complaints/:id", server.getComplaint)
	api.PUT("/complaints/:id", requireCapability(capManageComplaints, "hod", "admin", "delegated_admin"), server.updateComplaint)
	api.DELETE("/complaints/:id", requireCapability(capManageComplaints, "hod", "admin", "delegated_admin"), server.deleteComplaint)
	api.POST("/complaints/:id/assign", requireCapability(capManageComplaints, "hod", "admin", "delegated_admin"), server.assignComplaint)
	api.POST("/complaints/:id/resolve", requireCapability(capManageComplaints, "hod", "admin", "delegated_admin"), server.resolveComplaint)
	api.GET("/complaints/:id/history", server.listComplaintHistory)

	// ── Roles ──
	rolesGroup := api.Group("/roles")
	{
		rolesGroup.GET("", server.listRoles)
		rolesGroup.POST("", requireCapability(capManageUsers, "hod", "admin"), server.createRole)
		rolesGroup.POST("/assign", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.assignUserRole)
		rolesGroup.POST("/revoke", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.revokeUserRole)
		rolesGroup.GET("/user/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listUserRoles)
		rolesGroup.GET("/user/:id/names", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listUserRolesByName)
		rolesGroup.GET("/students", requireCapability(capManageUsers, "hod", "admin", "delegated_admin", "exam_officer"), server.searchStudentsForRoleManagement)
		rolesGroup.GET("/logs", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listRoleAssignmentLogs)
		rolesGroup.GET("/logs/user/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listRoleLogsByUser)
		rolesGroup.GET("/additional-count", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.countStudentsWithAdditionalRoles)
		rolesGroup.POST("/promote", requireCapability(capManageUsers, "hod", "admin"), server.promoteUser)
		rolesGroup.GET("/promotions", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listPromotions)
		rolesGroup.GET("/promotable-students", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listPromotableStudents)
	}

	// ── Campus Connect ──
	connectPrivate := api.Group("/campus-connect/media")
	connectPrivate.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	connectPrivate.Use(middleware.KeyedRateLimit(server.redisCache, "connect-media", 120, time.Minute, func(c *gin.Context) string {
		t, ok := tenant.IDFrom(c.Request.Context())
		if !ok || getUserID(c) == uuid.Nil {
			return ""
		}
		return t.String() + ":" + getUserID(c).String()
	}))
	connectPrivate.POST("/recording-intents", server.connectRecordingIntent)
	connectPrivate.POST("", server.uploadConnectMedia)
	connectPrivate.GET("/:id", server.getConnectMedia)
	connectPrivate.GET("/:id/:action", server.getConnectMedia)
	connectPrivate.DELETE("/:id", server.deleteConnectMedia)
	connect := api.Group("/campus-connect")
	{
		connect.POST("/connections", server.sendConnectionRequest)
		connect.PUT("/connections/:id", server.respondToConnection)
		connect.GET("/connections", server.listConnections)
		connect.GET("/connections/pending", server.listPendingRequests)
		connect.GET("/connections/sent", server.listSentPendingRequests)
		connect.GET("/connections/user-ids", server.getAllConnectionUserIds)
		connect.GET("/messages/unread", server.getUnreadCounts)
		connect.POST("/messages", server.sendConnectMessage)
		connect.GET("/messages/:id", server.listConnectMessages)
		connect.PUT("/messages/:id/read", server.markMessageRead)
		connect.GET("/directory", server.getStudentDirectory)
		connect.GET("/conversations", server.listMyDMConversations)
	}

	// ── Groups (Campus Connect group chat) ──
	groupsRoute := api.Group("/groups")
	{
		groupsRoute.POST("", server.createGroup)
		groupsRoute.GET("", server.listPublicGroups)
		groupsRoute.GET("/mine", server.listMyGroupConversations)
		groupsRoute.GET("/join/:code", server.getGroupByInviteCode)
		groupsRoute.GET("/:id", server.getGroup)
		groupsRoute.GET("/:id/invite-code", server.getGroupInviteCode)
		groupsRoute.POST("/:id/join", server.joinGroup)
		groupsRoute.POST("/:id/leave", server.leaveGroup)
		groupsRoute.GET("/:id/members", server.listGroupMembers)
		groupsRoute.POST("/:id/members", server.addGroupMember)
		groupsRoute.POST("/:id/messages", server.sendConnectMessage)
		groupsRoute.GET("/:id/messages", server.listConnectMessages)
	}

	// ── Backups ──
	backups := api.Group("/backups")
	{
		backups.GET("", requireCapability(capBackupData, "hod", "admin", "delegated_admin"), server.listBackups)
		backups.GET("/summary", requireCapability(capBackupData, "hod", "admin", "delegated_admin"), server.getBackupSummary)
		backups.POST("", requireCapability(capBackupData, "hod", "admin", "delegated_admin"), server.createBackup)
		backups.POST("/:id/restore", requireCapability(capBackupData, "hod", "admin", "delegated_admin"), server.restoreBackup)
	}

	// ── Alumni ──
	alumniGroup := api.Group("/alumni")
	{
		alumniGroup.GET("/status/my", server.getMyAlumniStatus)
		alumniGroup.PUT("/profile", server.updateMyAlumniProfile)
		alumniGroup.PUT("/profile/full", server.updateMyAlumniProfileFull)
		alumniGroup.GET("/dashboard/stats", server.getAlumniDashboardStats)
		alumniGroup.GET("/my-stats", server.getAlumniMyStats)
		alumniGroup.GET("/directory", server.searchAlumniDirectory)
		alumniGroup.GET("/mentors", server.listMentors)
		alumniGroup.POST("/mentorship/requests", middleware.RequireRoles("student", "class_rep", "project_coordinator", "event_coordinator", "alumni_rep"), server.requestMentorship)
		alumniGroup.GET("/mentorship/my", server.listMyMentorshipRequests)
		alumniGroup.PUT("/mentorship/requests/:id", requireCapability(capManageAlumni, "alumni", "hod", "admin", "delegated_admin"), server.updateMentorshipStatus)
		alumniGroup.POST("/status", server.createAlumniStatus)
		alumniGroup.GET("/status/:id", server.getAlumniStatus)
		alumniGroup.GET("", server.listAlumni)
		alumniGroup.PUT("/status/:id", server.updateAlumniStatus)
		alumniGroup.POST("/verify/:id", requireCapability(capManageAlumni, "hod", "admin", "delegated_admin"), server.verifyAlumni)
		alumniGroup.GET("/verifications/pending", requireCapability(capManageAlumni, "hod", "admin", "delegated_admin"), server.listPendingAlumniVerifications)
		alumniGroup.POST("/jobs", requireCapability(capManageAlumni, "alumni", "hod", "admin", "delegated_admin"), server.createJobPost)
		alumniGroup.GET("/jobs", server.listJobPosts)
		alumniGroup.GET("/jobs/:id", server.getJobPost)
		alumniGroup.PUT("/jobs/:id", server.updateJobPost)
		alumniGroup.GET("/jobs/user/:id", server.listUserJobPosts)
		alumniGroup.POST("/jobs/:id/apply", server.applyForJob)
		alumniGroup.GET("/jobs/:id/applications", server.listJobApplications)
		alumniGroup.PUT("/jobs/applications/:id", server.updateJobApplicationStatus)
		alumniGroup.GET("/jobs/applications/mine", server.listStudentJobApplications)
		alumniGroup.POST("/jobs/:id/view", server.incrementJobViews)
		alumniGroup.DELETE("/jobs/:id", requireCapability(capManageAlumni, "hod", "admin", "delegated_admin"), server.deleteJobPost)
		alumniGroup.POST("/events", requireCapability(capManageAlumni, "hod", "admin", "delegated_admin"), server.createAlumniEvent)
		alumniGroup.GET("/events", server.listAlumniEvents)
		alumniGroup.POST("/events/:id/register", server.registerForAlumniEvent)
		alumniGroup.GET("/events/:id/attendees", server.listAlumniEventAttendees)
		alumniGroup.POST("/donations", server.createDonation)
		alumniGroup.GET("/donations", requireCapability(capManageAlumni, "hod", "admin", "delegated_admin"), server.listDonations)
		alumniGroup.GET("/donations/mine", server.listMyDonations)
		alumniGroup.GET("/donations/stats", server.getDonationStats)
	}

	// ── Student Dashboard ──
	shortCache := middleware.CacheControl(30 * time.Second)
	api.GET("/dashboard/student", middleware.RequireRoles("student"), shortCache, server.getStudentDashboard)

	// ── Class Representative Management ──
	classRep := api.Group("/class-rep")
	{
		classRep.GET("/class-list", requireCapability(capManageUsers, "class_rep", "student", "admin", "delegated_admin", "hod"), server.getClassRepClassList)
		classRep.GET("/pending-registrations", requireCapability(capManageCourses, "class_rep", "student", "admin", "delegated_admin", "hod"), server.listPendingCourseRegistrations)
		classRep.GET("/pending-student-registrations", requireCapability(capManageCourses, "class_rep", "student", "admin", "delegated_admin", "hod"), server.listPendingStudentRegistrations)
		classRep.POST("/pending-student-registrations/:id/approve", requireCapability(capManageCourses, "class_rep", "admin", "delegated_admin", "hod"), server.approveStudentRegistration)
		classRep.POST("/appoint", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.appointClassRep)
		classRep.GET("/list", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listClassReps)
		classRep.DELETE("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.deactivateClassRep)

		// Attendance sessions — class_rep/staff only; "student" is deliberately
		// excluded here (unlike /checkin below, which is legitimate self-service).
		// A plain student must never be able to create, open, close, or view the
		// roster of an attendance session — only the assigned class rep or staff.
		classRep.POST("/attendance-sessions", requireCapability(capManageCourses, "class_rep", "admin", "delegated_admin", "hod"), server.createAttendanceSession)
		classRep.PUT("/attendance-sessions/:id/open", requireCapability(capManageCourses, "class_rep", "admin", "delegated_admin", "hod"), server.openAttendanceSession)
		classRep.PUT("/attendance-sessions/:id/close", requireCapability(capManageCourses, "class_rep", "admin", "delegated_admin", "hod"), server.closeAttendanceSession)
		classRep.GET("/attendance-sessions/mine", requireCapability(capManageCourses, "class_rep", "admin", "delegated_admin", "hod"), server.listMyAttendanceSessions)
		classRep.GET("/attendance-sessions/:id/checkins", requireCapability(capManageCourses, "class_rep", "admin", "delegated_admin", "hod"), server.listAttendanceSessionCheckins)
		classRep.POST("/checkin", requireCapability(capManageCourses, "class_rep", "student", "admin", "delegated_admin", "hod"), server.checkInStudent)

		// Reports
		classRep.POST("/reports", requireCapability(capManageComplaints, "class_rep", "admin", "delegated_admin", "hod"), server.submitClassRepReport)
		classRep.GET("/reports", requireCapability(capManageComplaints, "class_rep", "admin", "delegated_admin", "hod"), server.listClassRepReports)
		classRep.GET("/reports/all", requireCapability(capManageComplaints, "hod", "admin", "delegated_admin"), server.listAllClassRepReports)
		classRep.PUT("/reports/:id/status", requireCapability(capManageComplaints, "hod", "admin", "delegated_admin"), server.updateClassRepReportStatus)

		// Performance reviews
		classRep.POST("/performance", requireCapability(capViewAnalytics, "hod", "admin"), server.createPerformanceReview)
		classRep.GET("/performance", server.listPerformanceReviews)
	}

	// ── Lecturer Management ──
	lecturers := api.Group("/lecturers")
	{
		lecturers.GET("", requireCapability(capManageUsers, "hod", "admin", "delegated_admin", "exam_officer"), server.listLecturers)
		lecturers.GET("/attendance/pending", requireCapability(capManageCourses, "lecturer", "hod", "admin"), server.getLecturerPendingAttendanceReviews)
		lecturers.GET("/attendance/history", requireCapability(capManageCourses, "lecturer", "hod", "admin"), server.getLecturerAttendanceHistory)
		lecturers.GET("/attendance/overview", requireCapability(capManageCourses, "lecturer", "hod", "admin"), server.getLecturerCourseAttendanceOverview)
		lecturers.GET("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin", "lecturer"), server.getLecturerProfile)
		lecturers.PUT("/:id", requireCapability(capManageUsers, "hod", "admin", "delegated_admin", "lecturer"), server.updateLecturerProfile)
		lecturers.POST("/assign-course", requireCapability(capManageCourses, "hod", "admin", "delegated_admin", "exam_officer"), server.assignCourseToLecturer)
		lecturers.GET("/:id/assignments", requireCapability(capManageCourses, "hod", "admin", "delegated_admin", "lecturer", "exam_officer"), server.listLecturerAssignments)
		lecturers.DELETE("/assignments/:id", requireCapability(capManageCourses, "hod", "admin", "delegated_admin", "exam_officer"), server.removeCourseAssignment)

		// Leave
		lecturers.POST("/leave", middleware.RequireRoles("lecturer"), server.createLeaveRequestHandler)
		lecturers.GET("/leave/mine", middleware.RequireRoles("lecturer"), server.listMyLeaveRequests)
		lecturers.GET("/leave", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listAllLeaveRequests)
		lecturers.PUT("/leave/:id/status", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.updateLeaveStatusHandler)

		// Dashboard
		lecturers.GET("/dashboard/stats", middleware.RequireRoles("lecturer"), shortCache, server.getLecturerDashboardStats)
	}

	// ── Bursar Dashboard ──
	bursar := api.Group("/bursar")
	{
		bursar.GET("/dashboard", requireCapability(capManageFinance, "bursar_class", "bursar_dept", "hod", "delegated_admin"), server.getBursarDashboardStats)
		bursar.POST("/record-payment", requireCapability(capManageFinance, "bursar_class", "bursar_dept", "hod", "delegated_admin"), server.recordManualPayment)
	}

	// ── AI Integration ──
	aiServer := NewAIServer(server.ai)
	ai := api.Group("/ai")
	{
		ai.POST("/chat", aiServer.Chat)
		ai.GET("/quick-actions", aiServer.GetQuickActions)
		ai.POST("/feedback", aiServer.Feedback)
		ai.GET("/history", aiServer.GetHistory)
		ai.GET("/settings", aiServer.GetSettings)
		ai.PUT("/settings", aiServer.UpdateSettings)
	}

	// ── AI Predictions ──
	predictions := api.Group("/predictions")
	{
		predictions.GET("/gpa", middleware.RequireRoles("student"), server.getStudentGPAPrediction)
		predictions.GET("/at-risk", requireCapability(capViewAnalytics, "hod", "delegated_admin", "admin", "class_rep"), server.getAtRiskStudents)
		predictions.GET("/revenue", requireCapability(capManageFinance, "hod", "delegated_admin", "admin", "bursar_class", "bursar_dept"), server.getRevenueForecast)
		predictions.GET("/grade-distribution", requireCapability(capViewAnalytics, "hod", "delegated_admin", "admin", "lecturer"), server.getGradeDistribution)
		predictions.GET("/pass-rate/:id", requireCapability(capViewAnalytics, "hod", "delegated_admin", "admin", "lecturer"), server.getCoursePassRate)
		predictions.POST("/store", requireCapability(capViewAnalytics, "hod", "delegated_admin", "admin"), server.storeAIPrediction)
	}

	// ── Exportable Reports ──
	reports := api.Group("/reports")
	reports.Use(requireCapability(capViewAnalytics, "hod", "delegated_admin", "admin"))
	{
		reports.POST("", server.generateReport)
		reports.GET("", server.listReports)
	}

	// ── CRF signing: the admin uploads each authorized signer's signature
	// image; the student places/aligns the signatures on their own uploaded
	// course form, previews the stamped result, then approves. Standalone
	// document-signing utility, unrelated to the course-registration data
	// elsewhere in the app.
	crfSignatures := api.Group("/crf-signatures")
	crfSignatures.Use(requireCapability(capManageCourseForms, "hod", "delegated_admin", "admin", "exam_officer"))
	{
		crfSignatures.POST("/:kind", server.uploadCRFSignatureAsset)
		crfSignatures.DELETE("/:kind", server.deleteCRFSignatureAsset)
	}
	// The configured signature list is needed by staff (admin settings
	// page) and by students (to render the images on the placement
	// canvas), so it is registered once for any authenticated user.
	api.GET("/crf-signatures", server.listCRFSignatureAssets)

	crfSigning := api.Group("/crf-signing")
	{
		crfSigning.POST("/upload", server.uploadCRF)
		crfSigning.GET("/mine", server.getMyCRFSubmission)
		crfSigning.GET("/drafts", server.listMyCRFDrafts)
		crfSigning.GET("/history", server.listMyCRFHistory)
		crfSigning.GET("/all", requireCapability(capManageCourseForms, "hod", "delegated_admin", "admin", "exam_officer"), server.listAllCRFHistory)
		crfSigning.PUT("/:id/placements", server.saveCRFPlacements)
		crfSigning.POST("/:id/preview", server.previewCRFSubmission)
		crfSigning.POST("/:id/approve", server.approveCRF)
		crfSigning.GET("/:id/original", server.getCRFOriginal)
		crfSigning.GET("/:id/download", server.downloadCRFSubmission)
	}

	// ── CRF backlog: paid catch-up submissions for old/unsigned course forms
	// from past semesters, priced per-form at an admin-configurable rate.
	crfBacklog := api.Group("/crf-backlog")
	{
		crfBacklog.GET("/price", server.getCRFBacklogPrice)
		crfBacklog.PUT("/price", requireCapability(capManageFinance, "hod", "delegated_admin", "admin"), server.updateCRFBacklogPrice)
		crfBacklog.POST("/request", middleware.RequireRoles("student"), server.createCRFBacklogRequest)
		crfBacklog.GET("/mine", middleware.RequireRoles("student"), server.getMyCRFBacklogStatus)
		crfBacklog.POST("/upload", middleware.RequireRoles("student"), server.submitCRFBacklogForm)
	}

	// ── Graduation path (500L): dues-exempt CRF signing behind a one-off
	// admin-priced signing fee.
	graduation := api.Group("/graduation")
	{
		graduation.GET("/fee", server.getGraduationFee)
		graduation.PUT("/fee", requireCapability(capManageFinance, "hod", "delegated_admin", "admin"), server.updateGraduationFee)
		graduation.POST("/request", middleware.RequireRoles("student"), server.createGraduationRequest)
		graduation.GET("/mine", middleware.RequireRoles("student"), server.getMyGraduationStatus)
		graduation.GET("/requests", requireCapability(capManageFinance, "hod", "delegated_admin", "admin"), server.listGraduationRequests)
		graduation.POST("/requests", requireCapability(capManageFinance, "hod", "delegated_admin", "admin"), server.createWaivedGraduationRequest)
		graduation.POST("/requests/:id/clear", requireCapability(capManageFinance, "hod", "delegated_admin", "admin"), server.clearGraduationRequest)
	}

	// ── Security: Sessions ──
	sessionsAPI := api.Group("/sessions/security")
	{
		sessionsAPI.GET("", server.getMyActiveSessions)
		sessionsAPI.DELETE("/:id", server.revokeSession)
		sessionsAPI.DELETE("", server.revokeAllSessions)
	}

	// ── Study Planner ──
	studyTasks := api.Group("/study-tasks")
	{
		studyTasks.POST("", server.createStudyTask)
		studyTasks.GET("", server.listMyStudyTasks)
		studyTasks.GET("/upcoming", server.getUpcomingTasks)
		studyTasks.GET("/ai-plan", server.getAIStudyPlan)
		studyTasks.GET("/:id", server.getStudyTask)
		studyTasks.PUT("/:id", server.updateStudyTask)
		studyTasks.DELETE("/:id", server.deleteStudyTask)
	}

	// ── Class Notice Board ──
	notices := api.Group("/class-notices")
	{
		notices.POST("", requireCapability(capManageAnnouncements, "class_rep", "hod", "admin"), server.createClassNotice)
		notices.GET("", server.listClassNotices)
		notices.GET("/:id", server.getClassNotice)
		notices.PUT("/:id", requireCapability(capManageAnnouncements, "class_rep", "hod", "admin"), server.updateClassNotice)
		notices.DELETE("/:id", requireCapability(capManageAnnouncements, "class_rep", "hod", "admin"), server.deleteClassNotice)
		notices.POST("/:id/comments", server.createNoticeComment)
		notices.GET("/:id/comments", server.listNoticeComments)
	}

	// ── Departmental Calendar ──
	calendar := api.Group("/calendar")
	{
		calendar.POST("", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.createDepartmentalEvent)
		calendar.GET("", server.listDepartmentalEvents)
		calendar.GET("/:id/ics", server.downloadDepartmentalEventICS)
		calendar.GET("/:id", server.getDepartmentalEvent)
		calendar.PUT("/:id", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.updateDepartmentalEvent)
		calendar.DELETE("/:id", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.deleteDepartmentalEvent)
	}

	// ── Expenses ──
	expenses := api.Group("/expenses")
	{
		expenses.POST("", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "delegated_admin"), server.createExpense)
		expenses.GET("", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "delegated_admin"), server.listExpenses)
		expenses.GET("/summary", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "delegated_admin"), server.getExpenseSummary)
		expenses.GET("/by-category", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "delegated_admin"), server.getExpensesByCategory)
		expenses.GET("/:id", requireCapability(capManageFinance, "hod", "admin", "bursar_dept", "delegated_admin"), server.getExpense)
		expenses.PUT("/:id/status", requireCapability(capManageFinance, "hod", "admin", "delegated_admin"), server.updateExpenseStatus)
	}

	// ── In-App Feedback ──
	feedback := api.Group("/feedback")
	{
		feedback.POST("", server.createFeedback)
		feedback.GET("", requireCapability(capManageComplaints, "hod", "admin", "delegated_admin"), server.listFeedback)
		feedback.GET("/my", server.listMyFeedback)
		feedback.GET("/:id", requireCapability(capManageComplaints, "hod", "admin", "delegated_admin"), server.getFeedback)
		feedback.PUT("/:id/status", requireCapability(capManageComplaints, "hod", "admin", "delegated_admin"), server.updateFeedbackStatus)
	}

	// ── Help Center ──
	help := api.Group("/help")
	{
		help.GET("", server.listHelpArticles)
		help.GET("/search", server.searchHelpArticles)
		help.GET("/:id", server.getHelpArticle)
		help.POST("/:id/helpful", server.markHelpArticleHelpful)
		help.POST("", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"), server.createHelpArticle)
		help.PUT("/:id", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"), server.updateHelpArticle)
		help.DELETE("/:id", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"), server.deleteHelpArticle)
	}

	// ── Feature Flags ──
	featureFlags := api.Group("/feature-flags")
	{
		featureFlags.GET("", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.listFeatureFlags)
		featureFlags.POST("", requireCapability(capManageSettings, "hod", "admin"), server.createFeatureFlag)
		featureFlags.GET("/:name", requireCapability(capManageSettings, "hod", "admin", "delegated_admin"), server.getFeatureFlag)
		featureFlags.PUT("/:name", requireCapability(capManageSettings, "hod", "admin"), server.updateFeatureFlag)
		featureFlags.PATCH("/:name/toggle", requireCapability(capManageSettings, "hod", "admin"), server.toggleFeatureFlag)
		featureFlags.DELETE("/:name", requireCapability(capManageSettings, "hod", "admin"), server.deleteFeatureFlag)
	}

	// ── GPA Calculator Scenarios ──
	gpaScenarios := api.Group("/gpa-scenarios")
	{
		gpaScenarios.POST("", server.createGPAScenario)
		gpaScenarios.GET("", server.listGPAScenarios)
		gpaScenarios.GET("/:id", server.getGPAScenario)
		gpaScenarios.PUT("/:id", server.updateGPAScenario)
		gpaScenarios.DELETE("/:id", server.deleteGPAScenario)
	}

	// ── Universal Search ──
	api.GET("/search", server.universalSearch)

	// ── Campus Connect V2: Feed & Social ──
	feed := api.Group("/feed")
	{
		feed.POST("", server.createFeedPost)
		feed.GET("", server.listFeedPosts)
		feed.GET("/suggestions", server.getConnectionSuggestions)
		feed.GET("/bookmarks", server.listUserBookmarks)
		feed.GET("/search", server.searchPeople)
		feed.GET("/:id", server.getFeedPost)
		feed.DELETE("/:id", server.deleteFeedPost)
		feed.POST("/:id/hide", server.hideFeedPost)
		feed.POST("/:id/react", server.togglePostReaction)
		feed.GET("/:id/reactions", server.listPostReactions)
		feed.POST("/:id/comments", server.createPostComment)
		feed.GET("/:id/comments", server.listPostComments)
		feed.POST("/:id/bookmark", server.togglePostBookmark)
	}

	// ── Campus Connect V2: Profiles ──
	campusProfile := api.Group("/campus-profile")
	{
		campusProfile.POST("", server.upsertCampusProfile)
		campusProfile.GET("/:user_id", server.getCampusProfile)
	}

	// ── Campus Connect V2: Message Reactions ──
	api.POST("/messages/:id/react", server.toggleMessageReaction)

	// ── Campus Connect V2: Group Files ──
	api.POST("/groups/:id/files", server.uploadGroupFile)
	api.GET("/groups/:id/files", server.listGroupFiles)

	// ── Campus Connect V2: Moderation ──
	api.POST("/reports/campus", server.createCampusReport)
	api.GET("/reports/campus", requireCapability(capManageComplaints, "hod", "admin", "delegated_admin"), server.listCampusReports)
	api.PUT("/reports/campus/:id/status", requireCapability(capManageComplaints, "hod", "admin", "delegated_admin"), server.updateCampusReportStatus)
	api.POST("/strikes", requireCapability(capManageComplaints, "hod", "admin"), server.createConnectionStrikeHandler)

	api.DELETE("/comments/:id", server.deletePostComment)

	// ── Verification & Onboarding V2 ──
	verification := api.Group("/verification")
	verification.Use(requireCapability(capManageUsers, "hod", "admin", "delegated_admin"))
	{
		verification.POST("/bulk-upload", server.bulkUploadVerificationRecords)
		verification.GET("/records", server.listVerificationRecords)
		verification.PUT("/records/:id", server.updateVerificationRecord)
		verification.GET("/unverified", server.listUnverifiedStudents)
	}

	// ── Student Onboarding V2 ──
	api.POST("/onboarding", server.createStudentOnboarding)
	api.GET("/onboarding/status", server.getStudentOnboarding)
	api.GET("/onboarding/admin/list", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.listStudentOnboardings)
	api.GET("/onboarding/admin/counts", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.countStudentOnboardingsByStatus)
	api.PUT("/onboarding/:id/status", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.updateStudentOnboardingStatus)
	api.POST("/onboarding/bulk-approve", requireCapability(capManageUsers, "hod", "admin", "delegated_admin"), server.bulkApproveStudentOnboardings)

	// ── Enhanced Announcements V2 ──
	announcementsV2 := api.Group("/announcements")
	{
		announcementsV2.GET("/feed", server.listStudentAnnouncements)
		announcementsV2.GET("/search", server.searchStudentAnnouncements)
		announcementsV2.GET("/templates", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"), server.listAnnouncementTemplatesHandler)
		announcementsV2.POST("/templates", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"), server.createAnnouncementTemplateHandler)
	}
	adminAnn := api.Group("/announcements")
	adminAnn.Use(requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"))
	{
		adminAnn.POST("", server.createAnnouncementV2)
		adminAnn.GET("/admin", server.listAdminAnnouncements)
		adminAnn.GET("/stats", server.getAnnouncementStats)
	}
	api.GET("/announcements/:id", server.getAnnouncementV2)
	api.PUT("/announcements/:id", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"), server.updateAnnouncementV2)
	api.DELETE("/announcements/:id", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"), server.deleteAnnouncementV2)
	api.POST("/announcements/:id/publish", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"), server.publishAnnouncement)
	api.POST("/announcements/:id/archive", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"), server.archiveAnnouncement)

	// ── Announcement Read Receipts ──
	api.POST("/announcements/:id/read", server.markAnnouncementRead)
	api.POST("/announcements/:id/acknowledge", server.acknowledgeAnnouncement)
	api.GET("/announcements/:id/read-status", server.getAnnouncementReadStatus)
	api.GET("/announcements/:id/receipts", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"), server.listAnnouncementReceipts)
	api.GET("/announcements/:id/unacknowledged", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"), server.listUnacknowledgedStudentsHandler)
	api.GET("/announcements/:id/receipt-stats", requireCapability(capManageAnnouncements, "hod", "admin", "delegated_admin"), server.getReceiptStats)

	// ── Announcement Comments ──
	api.POST("/announcements/:id/comments", server.createAnnouncementCommentHandler)
	api.GET("/announcements/:id/comments", server.listAnnouncementCommentsHandler)
	api.DELETE("/announcements/comments/:id", server.deleteAnnouncementCommentHandler)

	server.router = router
	return server
}

// newEngine returns the HTTP engine for the API.
//
// ContextWithFallback makes a *gin.Context forward Value (and Done, Err,
// Deadline) to its request's context. Tenant binding replaces the request
// context (see bindTenant and the TenantScope middleware), and most handlers
// pass the gin context itself to database calls. Without this setting the
// department is invisible to those calls, and every query fails closed.
func newEngine() *gin.Engine {
	engine := gin.New()
	engine.ContextWithFallback = true
	return engine
}

func (server *Server) Router() *gin.Engine {
	return server.router
}

func (server *Server) healthCheck(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	dbOK := true
	if err := server.dbPool.Ping(ctx); err != nil {
		dbOK = false
	}

	status := http.StatusOK
	if !dbOK {
		status = http.StatusServiceUnavailable
	}

	c.JSON(status, gin.H{
		"status": map[bool]string{true: "healthy", false: "degraded"}[dbOK],
		"checks": gin.H{
			"database": map[string]interface{}{
				"status": map[bool]string{true: "up", false: "down"}[dbOK],
			},
		},
	})
}

// Close releases resources held by the server.
func (server *Server) Close() {
	if server.redisCache != nil {
		_ = server.redisCache.Close()
	}
}

func (server *Server) requireInternalCronAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if server.config.InternalCronSecret == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "cron secret not configured"})
			return
		}
		secret := c.GetHeader("X-Internal-Secret")
		if secret == "" {
			auth := c.GetHeader("Authorization")
			if strings.HasPrefix(auth, "Bearer ") {
				secret = strings.TrimPrefix(auth, "Bearer ")
			}
		}
		if subtle.ConstantTimeCompare([]byte(secret), []byte(server.config.InternalCronSecret)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or missing cron secret"})
			return
		}
		c.Next()
	}
}

func (server *Server) triggerRemindersCron(c *gin.Context) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	server.TriggerStudyTaskReminders(ctx)
	c.JSON(http.StatusOK, gin.H{"status": "ok", "job": "study_task_reminders"})
}

func (server *Server) triggerBirthdaysCron(c *gin.Context) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	server.TriggerBirthdayGreetings(ctx)
	c.JSON(http.StatusOK, gin.H{"status": "ok", "job": "birthdays"})
}

func (server *Server) triggerAllCron(c *gin.Context) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	server.TriggerStudyTaskReminders(ctx)
	server.TriggerBirthdayGreetings(ctx)
	c.JSON(http.StatusOK, gin.H{"status": "ok", "job": "all"})
}
