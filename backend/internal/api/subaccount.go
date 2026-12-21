package api

import (
	"net/http"
	"strings"

	"github.com/aces/backend/internal/payment"
	"github.com/aces/backend/internal/tenant"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type setupSubaccountRequest struct {
	BusinessName        string `json:"businessName" binding:"required,min=1"`
	SettlementBank      string `json:"settlementBank" binding:"required,min=1"`
	BankName            string `json:"bankName" binding:"required,min=1"`
	AccountNumber       string `json:"accountNumber" binding:"required,len=10"`
	PrimaryContactEmail string `json:"primaryContactEmail" binding:"required,email"`
}

type updateSubaccountRequest struct {
	BusinessName        *string `json:"businessName"`
	SettlementBank      *string `json:"settlementBank"`
	BankName            *string `json:"bankName"`
	AccountNumber       *string `json:"accountNumber"`
	PrimaryContactEmail *string `json:"primaryContactEmail"`
}

type resolveAccountRequest struct {
	AccountNumber string `json:"accountNumber" binding:"required,len=10"`
	BankCode      string `json:"bankCode" binding:"required,min=1"`
}

func toSubaccountResponse(t tenant.Tenant, fallbackCode string) gin.H {
	code := strings.TrimSpace(t.PaystackSubaccountCode)
	if code == "" {
		code = strings.TrimSpace(fallbackCode)
	}
	return gin.H{
		"subaccountCode": nullIfEmpty(code),
		"organizationId": t.ID,
		"organizationName": t.Name,
		"bankCode":       nullIfEmpty(t.PaystackBankCode),
		"bankName":       nullIfEmpty(t.PaystackBankName),
		"accountNumber":  nullIfEmpty(t.PaystackAccountNumber),
		"accountName":    nullIfEmpty(t.PaystackAccountName),
		"configured":     code != "",
	}
}

func nullIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func (server *Server) listPaystackBanks(ctx *gin.Context) {
	client := payment.NewPaystackClient(server.config.PaystackSecretKey, server.config.PaystackPublicKey)
	banks, err := client.ListBanks()
	if err != nil {
		ctx.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"banks": banks})
}

func (server *Server) resolvePaystackAccount(ctx *gin.Context) {
	var req resolveAccountRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "accountNumber (10 digits) and bankCode are required"})
		return
	}
	client := payment.NewPaystackClient(server.config.PaystackSecretKey, server.config.PaystackPublicKey)
	resolved, err := client.ResolveBankAccount(req.AccountNumber, req.BankCode)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, resolved)
}

func (server *Server) getSubaccount(ctx *gin.Context) {
	t, ok := tenant.From(ctx.Request.Context())
	if !ok {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "unknown department"})
		return
	}
	ctx.JSON(http.StatusOK, toSubaccountResponse(t, server.config.PaystackFeeSubaccountCode))
}

func (server *Server) setupSubaccount(ctx *gin.Context) {
	t, ok := tenant.From(ctx.Request.Context())
	if !ok {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "unknown department"})
		return
	}
	if strings.TrimSpace(t.PaystackSubaccountCode) != "" {
		ctx.JSON(http.StatusConflict, gin.H{"error": "subaccount already exists for this department; use update instead"})
		return
	}

	var req setupSubaccountRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "all subaccount fields are required (10-digit account number)"})
		return
	}

	client := payment.NewPaystackClient(server.config.PaystackSecretKey, server.config.PaystackPublicKey)
	// 1. Validate bank account with Paystack first.
	if _, err := client.ResolveBankAccount(req.AccountNumber, req.SettlementBank); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "bank account verification failed: " + err.Error()})
		return
	}

	// 2. Create subaccount on Paystack with percentage_charge=100 so flat fees
	//    or 100%-fee transactions (like the ₦200 CRF fee) route to this subaccount,
	//    while transaction_charge routes the department share to the main account.
	created, err := client.CreateSubaccount(payment.SubaccountRequest{
		BusinessName:        req.BusinessName,
		SettlementBank:      req.SettlementBank,
		AccountNumber:       req.AccountNumber,
		PercentageCharge:    100,
		PrimaryContactEmail: req.PrimaryContactEmail,
	})
	if err != nil {
		ctx.JSON(http.StatusBadGateway, gin.H{"error": "could not create Paystack subaccount: " + err.Error()})
		return
	}

	// 3. Persist locally after Paystack succeeds.
	updated, err := server.tenants.UpdateSubaccount(ctx.Request.Context(), t.ID, tenant.SubaccountInput{
		SubaccountCode: created.SubaccountCode,
		BankCode:       req.SettlementBank,
		BankName:       req.BankName,
		AccountNumber:  req.AccountNumber,
		AccountName:    req.BusinessName,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save subaccount configuration"})
		return
	}
	ctx.JSON(http.StatusCreated, toSubaccountResponse(updated, server.config.PaystackFeeSubaccountCode))
}

func (server *Server) updateSubaccountHandler(ctx *gin.Context) {
	t, ok := tenant.From(ctx.Request.Context())
	if !ok {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "unknown department"})
		return
	}
	code := strings.TrimSpace(t.PaystackSubaccountCode)
	if code == "" {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "no subaccount configured yet; create one first"})
		return
	}

	var req updateSubaccountRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid subaccount update payload"})
		return
	}

	effectiveAccount := t.PaystackAccountNumber
	if req.AccountNumber != nil && *req.AccountNumber != "" {
		if len(*req.AccountNumber) != 10 {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "accountNumber must be 10 digits"})
			return
		}
		effectiveAccount = *req.AccountNumber
	}
	effectiveBank := t.PaystackBankCode
	if req.SettlementBank != nil && *req.SettlementBank != "" {
		effectiveBank = *req.SettlementBank
	}
	effectiveBankName := t.PaystackBankName
	if req.BankName != nil && *req.BankName != "" {
		effectiveBankName = *req.BankName
	}
	effectiveName := t.PaystackAccountName
	if req.BusinessName != nil && *req.BusinessName != "" {
		effectiveName = *req.BusinessName
	}

	client := payment.NewPaystackClient(server.config.PaystackSecretKey, server.config.PaystackPublicKey)
	if (req.SettlementBank != nil || req.AccountNumber != nil) && effectiveBank != "" && effectiveAccount != "" {
		if _, err := client.ResolveBankAccount(effectiveAccount, effectiveBank); err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "bank account verification failed: " + err.Error()})
			return
		}
	}

	emailAddr := ""
	if req.PrimaryContactEmail != nil {
		emailAddr = *req.PrimaryContactEmail
	}
	if _, err := client.UpdateSubaccount(code, payment.SubaccountRequest{
		BusinessName:        effectiveName,
		SettlementBank:      effectiveBank,
		AccountNumber:       effectiveAccount,
		PercentageCharge:    100,
		PrimaryContactEmail: emailAddr,
	}); err != nil {
		ctx.JSON(http.StatusBadGateway, gin.H{"error": "could not update Paystack subaccount: " + err.Error()})
		return
	}

	updated, err := server.tenants.UpdateSubaccount(ctx.Request.Context(), t.ID, tenant.SubaccountInput{
		SubaccountCode: code,
		BankCode:       effectiveBank,
		BankName:       effectiveBankName,
		AccountNumber:  effectiveAccount,
		AccountName:    effectiveName,
	})
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save subaccount configuration"})
		return
	}
	ctx.JSON(http.StatusOK, toSubaccountResponse(updated, server.config.PaystackFeeSubaccountCode))
}

// applyFeeSubaccountSplit routes ONLY the platform/processing fee (e.g. ₦200 or ₦300)
// to the configured fee subaccount while keeping the department's dues/backlog share
// in the main Paystack account via transaction_charge.
func (server *Server) applyFeeSubaccountSplit(ctx *gin.Context, req *payment.InitPaymentRequest, totalAmount, feeAmount decimal.Decimal) {
	if !feeAmount.IsPositive() || !totalAmount.IsPositive() {
		return
	}
	var subaccountCode string
	if t, ok := tenant.From(ctx.Request.Context()); ok {
		subaccountCode = strings.TrimSpace(t.PaystackSubaccountCode)
	}
	if subaccountCode == "" {
		subaccountCode = strings.TrimSpace(server.config.PaystackFeeSubaccountCode)
	}
	if subaccountCode == "" {
		return
	}

	realizedFee := feeAmount
	if realizedFee.GreaterThan(totalAmount) {
		realizedFee = totalAmount
	}
	mainAccountShare := totalAmount.Sub(realizedFee)
	req.Subaccount = subaccountCode
	req.Bearer = "account"
	if mainAccountShare.IsPositive() {
		chargeKobo := mainAccountShare.Mul(decimal.NewFromInt(100)).IntPart()
		req.TransactionCharge = &chargeKobo
	}
}
