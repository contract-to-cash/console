package api

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/contract-to-cash/console/internal/readmodel"
	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/contract"
	"github.com/contract-to-cash/core/domain/invoice"
	"github.com/contract-to-cash/core/domain/payment"
	"github.com/contract-to-cash/core/domain/pricing"
	"github.com/contract-to-cash/core/domain/shared"
	"github.com/contract-to-cash/core/eventstore"
	"github.com/contract-to-cash/core/infrastructure/inmemory"
)

var fixedNow = time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

type fixture struct {
	handler    http.Handler
	accountID  shared.AccountID
	contractID shared.ContractID
	invoiceID  shared.InvoiceID
}

type fakeDirectory struct {
	customers []port.Customer
}

func (d *fakeDirectory) Search(_ context.Context, query string, page port.PageRequest) (port.Page[port.Customer], error) {
	var hits []port.Customer
	for _, c := range d.customers {
		if strings.Contains(c.Name, query) || strings.Contains(c.Email, query) {
			hits = append(hits, c)
		}
	}
	return port.Page[port.Customer]{Items: hits}, nil
}

func (d *fakeDirectory) Get(_ context.Context, id shared.AccountID) (*port.Customer, error) {
	for _, c := range d.customers {
		if c.AccountID == id {
			return &c, nil
		}
	}
	return nil, nil
}

// newFixture wires a full in-memory stack: one active contract, one draft
// invoice (total 990 JPY), one pending payment, and a customer directory.
func newFixture(t *testing.T, withDirectory bool) fixture {
	t.Helper()
	ctx := context.Background()
	clock := shared.FixedClock{FixedTime: fixedNow}
	store := inmemory.NewInMemoryEventStore(clock)
	contractRepo := inmemory.NewInMemoryContractRepository(store, clock)
	invoiceRepo := inmemory.NewInMemoryInvoiceRepository(clock)
	paymentRepo := inmemory.NewInMemoryPaymentRepository()
	balanceRepo := inmemory.NewInMemoryBalanceRepository(clock)

	accountID := shared.NewAccountID()

	agg := contract.NewContractAggregate(shared.NewContractID(), clock)
	err := agg.Create(contract.CreateContractCommand{
		IdempotencyKey: "idem-1",
		AccountID:      accountID,
		PriceID:        shared.NewPriceID(),
		ContractType:   contract.ContractTypeSubscription,
		Interval:       pricing.Monthly(),
		Price:          shared.NewMoney(big.NewRat(1000, 1), shared.CurrencyJPY),
		BasePrice:      shared.Zero(shared.CurrencyJPY),
		AutoRenew:      true,
	}, eventstore.EventMetadata{UserID: "tester"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := agg.Activate(eventstore.EventMetadata{UserID: "tester"}); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	if err := contractRepo.Save(ctx, agg); err != nil {
		t.Fatalf("save contract: %v", err)
	}

	inv, err := invoice.NewInvoice(
		shared.NewInvoiceID(), accountID, agg.ContractID(),
		shared.NewMoney(big.NewRat(1000, 1), shared.CurrencyJPY),
		shared.NewMoney(big.NewRat(100, 1), shared.CurrencyJPY),
		shared.NewMoney(big.NewRat(90, 1), shared.CurrencyJPY),
		invoice.WithIssueDate(fixedNow),
		invoice.WithDueDate(fixedNow.AddDate(0, 0, 30)),
	)
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	if err := invoiceRepo.Save(ctx, inv); err != nil {
		t.Fatalf("save invoice: %v", err)
	}

	pay := payment.NewPayment(shared.NewPaymentID(), inv.ID(),
		shared.NewMoney(big.NewRat(990, 1), shared.CurrencyJPY),
		payment.PaymentMethodCreditCard, "gw-tx-1", fixedNow)
	if err := paymentRepo.Save(ctx, pay); err != nil {
		t.Fatalf("save payment: %v", err)
	}

	cfg := Config{
		Contracts:  readmodel.NewContracts(contractRepo, store, clock),
		Invoices:   readmodel.NewInvoices(invoiceRepo),
		Payments:   readmodel.NewPayments(paymentRepo, invoiceRepo),
		Balances:   readmodel.NewBalances(balanceRepo, clock),
		Currencies: []shared.Currency{shared.CurrencyJPY},
		Clock:      clock,
		Timeline:   true,
	}
	if withDirectory {
		cfg.Customers = &fakeDirectory{customers: []port.Customer{
			{AccountID: accountID, Name: "Alice Example", Email: "alice@example.com"},
		}}
	}

	return fixture{
		handler:    NewServer(cfg).Handler(),
		accountID:  accountID,
		contractID: agg.ContractID(),
		invoiceID:  inv.ID(),
	}
}

func get(t *testing.T, h http.Handler, path string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var body map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid JSON from %s: %v\n%s", path, err, rec.Body.String())
		}
	}
	return rec.Code, body
}

func items(t *testing.T, body map[string]any) []any {
	t.Helper()
	list, ok := body["items"].([]any)
	if !ok {
		t.Fatalf("response has no items array: %v", body)
	}
	return list
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object, got %T: %v", v, v)
	}
	return m
}

func TestMeta(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, "/api/v1/meta")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	features := asMap(t, body["features"])
	if features["customers"] != false || features["timeline"] != true || features["balances"] != true {
		t.Errorf("unexpected features: %v", features)
	}
}

func TestAccountContracts(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, "/api/v1/accounts/"+f.accountID.String()+"/contracts")
	if code != http.StatusOK {
		t.Fatalf("status = %d: %v", code, body)
	}
	list := items(t, body)
	if len(list) != 1 {
		t.Fatalf("expected 1 contract, got %d", len(list))
	}
	c := asMap(t, list[0])
	if c["id"] != f.contractID.String() || c["status"] != "active" {
		t.Errorf("unexpected contract: %v", c)
	}
	price := asMap(t, c["price"])
	if price["amount"] != "1000" || price["currency"] != "JPY" {
		t.Errorf("unexpected price: %v", price)
	}
}

func TestContractDetailAndTimeline(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, "/api/v1/contracts/"+f.contractID.String())
	if code != http.StatusOK {
		t.Fatalf("detail status = %d: %v", code, body)
	}
	version, _ := body["version"].(float64)
	if body["id"] != f.contractID.String() || version < 1 {
		t.Errorf("unexpected detail: %v", body)
	}

	code, body = get(t, f.handler, "/api/v1/contracts/"+f.contractID.String()+"/timeline")
	if code != http.StatusOK {
		t.Fatalf("timeline status = %d: %v", code, body)
	}
	list := items(t, body)
	if len(list) != 2 {
		t.Fatalf("expected 2 timeline entries, got %d", len(list))
	}
	first := asMap(t, list[0])
	if first["event_type"] != "contract.created" || first["user_id"] != "tester" {
		t.Errorf("unexpected timeline entry: %v", first)
	}
}

func TestInvoiceDetailMoneyBreakdown(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, "/api/v1/invoices/"+f.invoiceID.String())
	if code != http.StatusOK {
		t.Fatalf("status = %d: %v", code, body)
	}
	total := asMap(t, body["total"])
	if total["amount"] != "990" {
		t.Errorf("total = %v, want 990", total)
	}
	subtotal := asMap(t, body["subtotal"])
	if subtotal["amount"] != "1000" {
		t.Errorf("subtotal = %v, want 1000", subtotal)
	}
	if body["status"] != "draft" {
		t.Errorf("status = %v, want draft", body["status"])
	}
}

func TestInvoicePayments(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, "/api/v1/invoices/"+f.invoiceID.String()+"/payments")
	if code != http.StatusOK {
		t.Fatalf("status = %d: %v", code, body)
	}
	list := items(t, body)
	if len(list) != 1 {
		t.Fatalf("expected 1 payment, got %d", len(list))
	}
	p := asMap(t, list[0])
	if p["method"] != "credit_card" && p["method"] != string(payment.PaymentMethodCreditCard) {
		t.Errorf("unexpected method: %v", p["method"])
	}
}

func TestNotFoundMapsTo404(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, "/api/v1/contracts/"+shared.NewContractID().String())
	if code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %v", code, body)
	}
	errObj := asMap(t, body["error"])
	if errObj["code"] != "not_found" {
		t.Errorf("error code = %v, want not_found", errObj["code"])
	}
}

// TestTimelineNotFoundMapsTo404 verifies that /contracts/{bogus}/timeline
// answers 404 like /contracts/{bogus}, rather than 200 with an empty list
// (issue #12 item 1).
func TestTimelineNotFoundMapsTo404(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, "/api/v1/contracts/"+shared.NewContractID().String()+"/timeline")
	if code != http.StatusNotFound {
		t.Fatalf("timeline of unknown contract: status = %d, want 404: %v", code, body)
	}
	errObj := asMap(t, body["error"])
	if errObj["code"] != "not_found" {
		t.Errorf("error code = %v, want not_found", errObj["code"])
	}
}

// TestInvalidLimitIs400 verifies that a non-integer ?limit surfaces as a 400
// rather than silently falling back to the default page size, matching the
// ?status= strictness (issue #12 item 4).
func TestInvalidLimitIs400(t *testing.T) {
	f := newFixture(t, false)

	// A non-integer limit is rejected across list endpoints sharing the parser.
	for _, path := range []string{
		"/api/v1/accounts/" + f.accountID.String() + "/invoices?limit=abc",
		"/api/v1/accounts/" + f.accountID.String() + "/contracts?limit=abc",
		"/api/v1/accounts/" + f.accountID.String() + "/payments?limit=abc",
		"/api/v1/contracts/" + f.contractID.String() + "/invoices?limit=abc",
		"/api/v1/invoices?status=draft&limit=abc",
	} {
		code, body := get(t, f.handler, path)
		if code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400: %v", path, code, body)
		}
		errObj := asMap(t, body["error"])
		if errObj["code"] != "invalid_limit" {
			t.Errorf("%s: error code = %v, want invalid_limit", path, errObj["code"])
		}
	}

	// An absent limit still succeeds with the default page.
	code, body := get(t, f.handler, "/api/v1/accounts/"+f.accountID.String()+"/invoices")
	if code != http.StatusOK {
		t.Fatalf("absent limit: status = %d, want 200: %v", code, body)
	}
}

// nilContractReader returns (nil, nil) from Get, imitating a host reader that
// follows the CustomerDirectory nil-customer convention the Reader contract
// forbids. The other methods are unused by the detail endpoint.
type nilContractReader struct{}

func (nilContractReader) ListByAccount(context.Context, shared.AccountID, port.PageRequest) (port.Page[port.ContractSummary], error) {
	return port.Page[port.ContractSummary]{}, nil
}
func (nilContractReader) Get(context.Context, shared.ContractID) (*port.ContractDetail, error) {
	return nil, nil
}
func (nilContractReader) History(context.Context, shared.ContractID) ([]port.TimelineEntry, error) {
	return nil, nil
}
func (nilContractReader) ListDueForRenewal(context.Context, time.Time) ([]port.ContractSummary, error) {
	return nil, nil
}
func (nilContractReader) ListTrialsEndingSoon(context.Context, time.Time) ([]port.ContractSummary, error) {
	return nil, nil
}

// nilInvoiceReader returns (nil, nil) from Get.
type nilInvoiceReader struct{}

func (nilInvoiceReader) ListByAccount(context.Context, shared.AccountID, port.PageRequest) (port.Page[port.InvoiceSummary], error) {
	return port.Page[port.InvoiceSummary]{}, nil
}
func (nilInvoiceReader) ListByContract(context.Context, shared.ContractID, port.PageRequest) (port.Page[port.InvoiceSummary], error) {
	return port.Page[port.InvoiceSummary]{}, nil
}
func (nilInvoiceReader) ListByStatus(context.Context, invoice.InvoiceStatus, port.PageRequest) (port.Page[port.InvoiceSummary], error) {
	return port.Page[port.InvoiceSummary]{}, nil
}
func (nilInvoiceReader) ListOverdue(context.Context, port.PageRequest) (port.Page[port.InvoiceSummary], error) {
	return port.Page[port.InvoiceSummary]{}, nil
}
func (nilInvoiceReader) Get(context.Context, shared.InvoiceID) (*port.InvoiceDetail, error) {
	return nil, nil
}

// nilBalanceReader returns (nil, nil) from Summary.
type nilBalanceReader struct{}

func (nilBalanceReader) Summary(context.Context, shared.AccountID, shared.Currency) (*port.BalanceSummary, error) {
	return nil, nil
}

// TestReaderNilReturnMapsTo404 verifies that a reader violating the Reader
// contract by returning (nil, nil) yields a 404 rather than a nil-dereference
// panic (which net/http would surface as a 500 + goroutine stack). Regression
// test for issue #10.
func TestReaderNilReturnMapsTo404(t *testing.T) {
	clock := shared.FixedClock{FixedTime: fixedNow}
	f := newFixture(t, false)

	cases := []struct {
		name string
		cfg  Config
		path string
	}{
		{
			name: "contract detail",
			cfg:  Config{Contracts: nilContractReader{}, Clock: clock},
			path: "/api/v1/contracts/" + f.contractID.String(),
		},
		{
			name: "invoice detail",
			cfg:  Config{Invoices: nilInvoiceReader{}, Clock: clock},
			path: "/api/v1/invoices/" + f.invoiceID.String(),
		},
		{
			name: "account balances",
			cfg: Config{
				Balances:   nilBalanceReader{},
				Currencies: []shared.Currency{shared.CurrencyJPY},
				Clock:      clock,
			},
			path: "/api/v1/accounts/" + f.accountID.String() + "/balances",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := NewServer(tc.cfg).Handler()
			code, body := get(t, handler, tc.path)
			if code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404: %v", code, body)
			}
			errObj := asMap(t, body["error"])
			if errObj["code"] != "not_found" {
				t.Errorf("error code = %v, want not_found", errObj["code"])
			}
		})
	}
}

func TestCustomerSearchWithoutDirectory(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, "/api/v1/customers?q=alice")
	if code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501: %v", code, body)
	}
}

func TestCustomerSearchWithDirectory(t *testing.T) {
	f := newFixture(t, true)
	code, body := get(t, f.handler, "/api/v1/customers?q=alice@example.com")
	if code != http.StatusOK {
		t.Fatalf("status = %d: %v", code, body)
	}
	list := items(t, body)
	if len(list) != 1 {
		t.Fatalf("expected 1 customer, got %d", len(list))
	}
	c := asMap(t, list[0])
	if c["name"] != "Alice Example" || c["account_id"] != f.accountID.String() {
		t.Errorf("unexpected customer: %v", c)
	}
}

func TestAccountProfileWithDirectory(t *testing.T) {
	f := newFixture(t, true)
	code, body := get(t, f.handler, "/api/v1/accounts/"+f.accountID.String())
	if code != http.StatusOK {
		t.Fatalf("status = %d: %v", code, body)
	}
	customer := asMap(t, body["customer"])
	if customer["email"] != "alice@example.com" {
		t.Errorf("unexpected customer: %v", customer)
	}
}

func TestAccountProfileWithoutDirectoryStillWorks(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, "/api/v1/accounts/"+f.accountID.String())
	if code != http.StatusOK {
		t.Fatalf("status = %d: %v", code, body)
	}
	if body["account_id"] != f.accountID.String() {
		t.Errorf("unexpected profile: %v", body)
	}
	if _, hasCustomer := body["customer"]; hasCustomer && body["customer"] != nil {
		t.Errorf("customer should be absent/null without a directory: %v", body["customer"])
	}
}

func TestAccountBalances(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, "/api/v1/accounts/"+f.accountID.String()+"/balances")
	if code != http.StatusOK {
		t.Fatalf("status = %d: %v", code, body)
	}
	list := items(t, body)
	if len(list) != 1 {
		t.Fatalf("expected 1 currency summary, got %d", len(list))
	}
	b := asMap(t, list[0])
	if b["currency"] != "JPY" {
		t.Errorf("unexpected balance summary: %v", b)
	}
}

func TestInvoicesByStatus(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, "/api/v1/invoices?status=draft")
	if code != http.StatusOK {
		t.Fatalf("status = %d: %v", code, body)
	}
	if len(items(t, body)) != 1 {
		t.Fatalf("expected 1 draft invoice")
	}

	code, body = get(t, f.handler, "/api/v1/invoices?status=overdue")
	if code != http.StatusOK {
		t.Fatalf("overdue status = %d: %v", code, body)
	}

	code, body = get(t, f.handler, "/api/v1/invoices")
	if code != http.StatusBadRequest {
		t.Fatalf("missing status should be 400, got %d: %v", code, body)
	}

	// An unknown/typo status is a 400, not a 200 with an empty list.
	code, body = get(t, f.handler, "/api/v1/invoices?status=drafttt")
	if code != http.StatusBadRequest {
		t.Fatalf("unknown status should be 400, got %d: %v", code, body)
	}

	// Every core invoice status is accepted (200).
	for _, s := range []string{
		"draft", "finalized", "issued", "paid",
		"partial_paid", "overdue", "voided", "refunded",
	} {
		code, body = get(t, f.handler, "/api/v1/invoices?status="+s)
		if code != http.StatusOK {
			t.Fatalf("status=%s should be 200, got %d: %v", s, code, body)
		}
	}
}

func TestViewsRenewals(t *testing.T) {
	f := newFixture(t, false)
	asOf := fixedNow.AddDate(1, 0, 0).Format(time.RFC3339)
	code, body := get(t, f.handler, "/api/v1/views/renewals?as_of="+asOf)
	if code != http.StatusOK {
		t.Fatalf("status = %d: %v", code, body)
	}
	if len(items(t, body)) != 1 {
		t.Fatalf("expected 1 due-for-renewal contract")
	}

	code, body = get(t, f.handler, "/api/v1/views/renewals?as_of=not-a-time")
	if code != http.StatusBadRequest {
		t.Fatalf("bad as_of should be 400, got %d: %v", code, body)
	}
}

func TestPaginationParamsRespected(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, fmt.Sprintf("/api/v1/accounts/%s/invoices?limit=1", f.accountID))
	if code != http.StatusOK {
		t.Fatalf("status = %d: %v", code, body)
	}
	if len(items(t, body)) != 1 {
		t.Fatalf("expected exactly 1 item under limit=1")
	}
}
