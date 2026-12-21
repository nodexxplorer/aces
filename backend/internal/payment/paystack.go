package payment

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type PaystackClient struct {
	secretKey string
	publicKey string
	client    *http.Client
}

func NewPaystackClient(secretKey, publicKey string) *PaystackClient {
	return &PaystackClient{
		secretKey: secretKey,
		publicKey: publicKey,
		client:    &http.Client{Timeout: 10 * time.Second},
	}
}

type InitPaymentRequest struct {
	Email             string   `json:"email"`
	Amount            int64    `json:"amount"` // in kobo (e.g. 10000 kobo = 100 NGN)
	Reference         string   `json:"reference,omitempty"`
	CallbackURL       string   `json:"callback_url,omitempty"`
	Metadata          Metadata `json:"metadata,omitempty"`
	Subaccount        string   `json:"subaccount,omitempty"`
	TransactionCharge *int64   `json:"transaction_charge,omitempty"`
	Bearer            string   `json:"bearer,omitempty"`
}

type Metadata map[string]interface{}

type InitPaymentResponse struct {
	Status  bool   `json:"status"`
	Message string `json:"message"`
	Data    struct {
		AuthorizationURL string `json:"authorization_url"`
		AccessCode       string `json:"access_code"`
		Reference        string `json:"reference"`
	} `json:"data"`
}

type VerifyPaymentResponse struct {
	Status  bool   `json:"status"`
	Message string `json:"message"`
	Data    struct {
		ID           int64     `json:"id"`
		Domain       string    `json:"domain"`
		Status       string    `json:"status"`
		Reference    string    `json:"reference"`
		Amount       int64     `json:"amount"`
		GatewayResponse string `json:"gateway_response"`
		PaidAt       string    `json:"paid_at"`
		CreatedAt    string    `json:"created_at"`
		Channel      string    `json:"channel"`
		Currency     string    `json:"currency"`
		Metadata     Metadata  `json:"metadata"`
	} `json:"data"`
}

func (c *PaystackClient) InitializePayment(req InitPaymentRequest) (*InitPaymentResponse, error) {
	if strings.HasPrefix(c.secretKey, "sk_test_mock_") {
		// Mock response
		resp := &InitPaymentResponse{
			Status:  true,
			Message: "Authorization URL created (mock)",
		}
		ref := req.Reference
		if ref == "" {
			ref = fmt.Sprintf("mock_ref_%d", time.Now().UnixNano())
		}
		resp.Data.AuthorizationURL = "https://checkout.paystack.com/mock-checkout/" + ref
		resp.Data.AccessCode = "mock_access_code_xyz"
		resp.Data.Reference = ref
		return resp, nil
	}

	url := "https://api.paystack.co/transaction/initialize"
	jsonData, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	httpReq, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create http request: %w", err)
	}

	httpReq.Header.Set("Authorization", "Bearer "+c.secretKey)
	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("http request failed: %w", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK && httpResp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("paystack returned status code %d", httpResp.StatusCode)
	}

	var resp InitPaymentResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&resp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	if !resp.Status {
		return nil, errors.New("paystack initialization failed: " + resp.Message)
	}

	return &resp, nil
}

func (c *PaystackClient) VerifyPayment(reference string) (*VerifyPaymentResponse, error) {
	if strings.HasPrefix(c.secretKey, "sk_test_mock_") {
		// Mock response
		resp := &VerifyPaymentResponse{
			Status:  true,
			Message: "Verification successful (mock)",
		}
		resp.Data.Status = "success"
		resp.Data.Reference = reference
		resp.Data.Amount = 500000 // 5000 NGN
		resp.Data.GatewayResponse = "Approved"
		resp.Data.PaidAt = time.Now().Format(time.RFC3339)
		resp.Data.Currency = "NGN"
		return resp, nil
	}

	url := fmt.Sprintf("https://api.paystack.co/transaction/verify/%s", reference)
	httpReq, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create http request: %w", err)
	}

	httpReq.Header.Set("Authorization", "Bearer "+c.secretKey)

	httpResp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("http request failed: %w", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("paystack returned status code %d", httpResp.StatusCode)
	}

	var resp VerifyPaymentResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&resp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	if !resp.Status {
		return nil, errors.New("paystack verification failed: " + resp.Message)
	}

	return &resp, nil
}

type BankInfo struct {
	Name string `json:"name"`
	Code string `json:"code"`
}

type ResolvedAccount struct {
	AccountNumber string `json:"account_number"`
	AccountName   string `json:"account_name"`
	BankID        int    `json:"bank_id"`
}

type SubaccountRequest struct {
	BusinessName        string  `json:"business_name"`
	SettlementBank      string  `json:"settlement_bank"`
	AccountNumber       string  `json:"account_number"`
	PercentageCharge    float64 `json:"percentage_charge"`
	PrimaryContactEmail string  `json:"primary_contact_email,omitempty"`
}

type SubaccountData struct {
	SubaccountCode string `json:"subaccount_code"`
	BusinessName   string `json:"business_name"`
	SettlementBank string `json:"settlement_bank"`
	AccountNumber  string `json:"account_number"`
}

func (c *PaystackClient) doPaystackJSON(method, path string, reqBody any, outData any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewBuffer(b)
	}
	httpReq, err := http.NewRequest(method, "https://api.paystack.co"+path, bodyReader)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.secretKey)
	if reqBody != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	httpResp, err := c.client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("http request failed: %w", err)
	}
	defer httpResp.Body.Close()

	var envelope struct {
		Status  bool            `json:"status"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(httpResp.Body).Decode(&envelope); err != nil {
		return fmt.Errorf("decode paystack response: %w", err)
	}
	if httpResp.StatusCode >= 400 || !envelope.Status {
		if envelope.Message != "" {
			return errors.New(envelope.Message)
		}
		return fmt.Errorf("paystack returned status code %d", httpResp.StatusCode)
	}
	if outData != nil && len(envelope.Data) > 0 {
		if err := json.Unmarshal(envelope.Data, outData); err != nil {
			return fmt.Errorf("decode paystack data: %w", err)
		}
	}
	return nil
}

// ListBanks returns active Nigerian banks from Paystack.
func (c *PaystackClient) ListBanks() ([]BankInfo, error) {
	if strings.HasPrefix(c.secretKey, "sk_test_mock_") {
		return []BankInfo{
			{Name: "Guaranty Trust Bank", Code: "058"},
			{Name: "Access Bank", Code: "044"},
			{Name: "Zenith Bank", Code: "057"},
			{Name: "United Bank for Africa", Code: "033"},
			{Name: "First Bank of Nigeria", Code: "011"},
		}, nil
	}
	var banks []BankInfo
	if err := c.doPaystackJSON(http.MethodGet, "/bank?country=nigeria", nil, &banks); err != nil {
		return nil, err
	}
	return banks, nil
}

// ResolveBankAccount verifies that an account number belongs to the selected bank.
func (c *PaystackClient) ResolveBankAccount(accountNumber, bankCode string) (*ResolvedAccount, error) {
	if strings.HasPrefix(c.secretKey, "sk_test_mock_") {
		return &ResolvedAccount{AccountNumber: accountNumber, AccountName: "MOCK ACCOUNT NAME", BankID: 1}, nil
	}
	params := url.Values{
		"account_number": {accountNumber},
		"bank_code":      {bankCode},
	}
	var out ResolvedAccount
	if err := c.doPaystackJSON(http.MethodGet, "/bank/resolve?"+params.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateSubaccount creates a Paystack subaccount and returns its subaccount_code.
func (c *PaystackClient) CreateSubaccount(req SubaccountRequest) (*SubaccountData, error) {
	if strings.HasPrefix(c.secretKey, "sk_test_mock_") {
		return &SubaccountData{
			SubaccountCode: "ACCT_mock_" + req.AccountNumber,
			BusinessName:   req.BusinessName,
			SettlementBank: req.SettlementBank,
			AccountNumber:  req.AccountNumber,
		}, nil
	}
	var out SubaccountData
	if err := c.doPaystackJSON(http.MethodPost, "/subaccount", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateSubaccount updates an existing Paystack subaccount by code.
func (c *PaystackClient) UpdateSubaccount(code string, req SubaccountRequest) (*SubaccountData, error) {
	if strings.HasPrefix(c.secretKey, "sk_test_mock_") {
		return &SubaccountData{
			SubaccountCode: code,
			BusinessName:   req.BusinessName,
			SettlementBank: req.SettlementBank,
			AccountNumber:  req.AccountNumber,
		}, nil
	}
	var out SubaccountData
	if err := c.doPaystackJSON(http.MethodPut, "/subaccount/"+url.PathEscape(code), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
