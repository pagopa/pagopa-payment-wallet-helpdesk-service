package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"

	"pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/app/api"
	"pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/app/wallet_service"
	repo "pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/repository"
)

type paymentWalletRepositoryStub struct {
	byID   func(context.Context, string) (*repo.WalletDocument, error)
	get    func(string, *string, *string, context.Context) ([]repo.WalletModel, error)
	delete func(context.Context, string) (bool, error)
}

func (r paymentWalletRepositoryStub) GetWalletByID(ctx context.Context, id string) (*repo.WalletDocument, error) {
	return r.byID(ctx, id)
}

func (r paymentWalletRepositoryStub) GetWallets(userID string, status, walletType *string, ctx context.Context) ([]repo.WalletModel, error) {
	return r.get(userID, status, walletType, ctx)
}

func (r paymentWalletRepositoryStub) DeleteWalletByID(ctx context.Context, id string) (bool, error) {
	return r.delete(ctx, id)
}

func TestDeleteWalletResults(t *testing.T) {
	for _, tc := range []struct {
		name        string
		found       bool
		err         error
		want        int
		call_delete bool
	}{
		{name: "existing wallet and deactivateable contract", found: true, want: http.StatusNoContent, call_delete: true},
		{name: "existing wallet and un-deactivateable contract", found: true, want: http.StatusConflict, call_delete: false},
		{name: "missing wallet", found: false, want: http.StatusNotFound, call_delete: false},
		{name: "api call failure", err: errors.New("mocked api call failure"), want: http.StatusBadGateway, call_delete: false},
		{name: "unauthorized", want: http.StatusBadGateway, call_delete: false},
		{name: "wallet found, delete failed", err: errors.New("secret database details"), found: true, want: http.StatusInternalServerError, call_delete: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			originalOutput := log.Writer()
			log.SetOutput(&logs)
			t.Cleanup(func() { log.SetOutput(originalOutput) })
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			const userID = "00000010-0000-4000-800d-000000000001"
			const walletID = "00000000-0000-4000-8000-000000000001"
			mockedWalletService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch tc.name {
				default:
					w.WriteHeader(http.StatusNoContent)
				case "existing wallet and un-deactivateable contract":
					w.WriteHeader(http.StatusConflict)
				case "missing wallet":
					w.WriteHeader(http.StatusNotFound)
				case "api call failure":
					w.WriteHeader(http.StatusInternalServerError)
				case "unauthorized":
					w.WriteHeader(http.StatusUnauthorized)
				}
			}))
			defer mockedWalletService.Close()

			walletClient, err := wallet_service.NewClientWithResponses(mockedWalletService.URL)
			if err != nil {
				t.Fatalf("Unable to initialize wallet client")
			}
			called := false
			s := &PaymentWalletHelpdeskService{
				paymentWalletRepository: paymentWalletRepositoryStub{
					delete: func(gotCtx context.Context, gotID string) (bool, error) {
						called = true
						if gotCtx != ctx || gotID != walletID {
							t.Fatalf("wrong reset arguments: ctx=%v, walletID=%q", gotCtx, gotID)
						}
						return tc.found, tc.err
					},
				},
				paymentWalletServiceClient: walletClient,
			}
			response, err := s.DeleteWallet(ctx, api.DeleteWalletRequestObject{
				WalletId: uuid.MustParse(walletID),
			})
			if err != nil {
				t.Fatalf("expected typed response, got error: %v", err)
			}
			if called != tc.call_delete {
				t.Fatalf("delete repository call = %t, want = %t: %v", called, tc.call_delete, err)
			}
			recorder := httptest.NewRecorder()
			if err := response.VisitDeleteWalletResponse(recorder); err != nil {
				t.Fatal(err)
			}
			if recorder.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, tc.want, recorder.Body.String())
			}
			if tc.want == http.StatusNoContent {
				if recorder.Body.Len() != 0 {
					t.Fatalf("expected empty response, got %s", recorder.Body.String())
				}
				return
			}
			var problem api.ProblemJson
			if err := json.Unmarshal(recorder.Body.Bytes(), &problem); err != nil ||
				problem.Status == nil || int(*problem.Status) != tc.want ||
				problem.Title == nil || *problem.Title == "" || problem.Detail == nil || *problem.Detail == "" {
				t.Fatalf("expected typed %d problem, got %s", tc.want, recorder.Body.String())
			}
			if tc.err != nil && strings.Contains(recorder.Body.String(), tc.err.Error()) {
				t.Fatalf("internal details leaked: %s", recorder.Body.String())
			}
		})
	}
}

func TestSearchWalletsPreservesRepositoryFiltersAndResponse(t *testing.T) {
	ctx := context.Background()
	const walletID = "00000000-0000-4000-8000-000000000001"
	status := api.WalletStatus("VALIDATED")
	walletType := api.WalletType("CARDS")
	s := &PaymentWalletHelpdeskService{paymentWalletRepository: paymentWalletRepositoryStub{
		get: func(userID string, gotStatus, gotType *string, gotCtx context.Context) ([]repo.WalletModel, error) {
			if userID != "user" || gotStatus == nil || *gotStatus != "VALIDATED" ||
				gotType == nil || *gotType != "CARDS" || gotCtx != ctx {
				t.Fatal("wallet search filters or context were not forwarded")
			}
			return []repo.WalletModel{{
				ID: walletID, Status: "VALIDATED", OnboardingChannel: "IO",
				Details:      repo.WalletDetailsModel{ClassDiscriminatorField: "it.pagopa.wallet.documents.wallets.details.CardDetails"},
				Applications: []repo.ApplicationModel{{ID: "IO", Status: "ENABLED"}},
			}}, nil
		},
	}}
	response, err := s.SearchWallets(ctx, api.GetWalletsByUserIdRequestObject{
		UserId: "user", Params: api.GetWalletsByUserIdParams{Status: &status, Type: &walletType},
	})
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	if err := response.VisitGetWalletsByUserIdResponse(recorder); err != nil {
		t.Fatal(err)
	}
	var body api.WalletsDetails
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusOK || len(body.Wallets) != 1 {
		t.Fatalf("unexpected wallet response: %d %s", recorder.Code, recorder.Body.String())
	}
	wallet := body.Wallets[0]
	if wallet.Id.String() != walletID || wallet.Status != "VALIDATED" || wallet.Type != "CARDS" ||
		wallet.OnboardingChannel != "IO" || len(wallet.Applications) != 1 ||
		wallet.Applications[0].Name != "IO" || wallet.Applications[0].Status != "ENABLED" {
		t.Fatalf("wallet details were not preserved: %+v", wallet)
	}
}

func TestGetWalletByIDMapsRepositoryResults(t *testing.T) {
	const walletID = "00000000-0000-4000-8000-000000000001"
	const created = "2024-06-17T14:58:40.428040266Z"
	const updated = "2024-06-17T14:58:52Z"
	spec, err := openapi3.NewLoader().LoadFromFile("../../api-spec/api.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		fields     bson.M
		err        error
		want       int
		wantFields string
	}{
		{name: "card wallet", fields: bson.M{
			"contractId": "contract", "validationOperationResult": "EXECUTED", "validationOperationType": "VERIFICATION",
			"validationErrorCode": "000", "errorReason": "reason", "ttl": int32(3600), "deactivationRetryCount": int32(0),
			"applications": bson.A{bson.M{
				"_id": "PAGOPA", "status": "ENABLED", "creationDate": created, "updateDate": updated,
				"metadata": bson.M{"key": "value", "unset": nil},
			}},
			"clients": bson.M{"IO": bson.M{"status": "ENABLED"}},
			"details": bson.M{
				"_class": "it.pagopa.wallet.documents.wallets.details.CardDetails", "type": "CARDS", "bin": "12345678",
				"lastFourDigits": "1234", "expiryDate": "209912", "brand": "VISA", "paymentInstrumentGatewayId": "instrument",
				"internalOnly": "not returned",
			},
		}, want: http.StatusOK, wantFields: `{
			"contractId":"contract","validationOperationResult":"EXECUTED","validationOperationType":"VERIFICATION",
			"validationErrorCode":"000","errorReason":"reason","ttl":3600,"deactivationRetryCount":0,
			"applications":[{"id":"PAGOPA","status":"ENABLED","creationDate":"` + created + `","updateDate":"` + updated + `","metadata":{"key":"value","unset":null}}],
			"clients":{"IO":{"status":"ENABLED"}},"details":{"type":"CARDS","bin":"12345678","lastFourDigits":"1234",
			"expiryDate":"209912","brand":"VISA","paymentInstrumentGatewayId":"instrument"}
		}`},
		{name: "PayPal wallet", fields: bson.M{"details": bson.M{
			"_class": "it.pagopa.wallet.documents.wallets.details.PayPalDetails", "pspId": "BCITITMM", "pspBusinessName": "Intesa",
		}}, want: http.StatusOK, wantFields: `{"details":{"maskedEmail":null,"pspId":"BCITITMM","pspBusinessName":"Intesa"}}`},
		{name: "wallet without details", fields: bson.M{"details": nil}, want: http.StatusOK, wantFields: `{}`},
		{name: "malformed wallet timestamp", fields: bson.M{"creationDate": "invalid"}, want: http.StatusInternalServerError},
		{name: "not found", want: http.StatusNotFound},
		{name: "database failure", err: errors.New("secret database details"), want: http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &PaymentWalletHelpdeskService{paymentWalletRepository: paymentWalletRepositoryStub{
				byID: func(_ context.Context, id string) (*repo.WalletDocument, error) {
					if id != walletID {
						t.Fatalf("wrong wallet id %q", id)
					}
					if tc.fields == nil {
						return nil, tc.err
					}
					doc := bson.M{"_id": walletID, "userId": "user", "status": "VALIDATED", "paymentMethodId": "method",
						"creationDate": created, "updateDate": updated, "onboardingChannel": "IO", "version": int32(4)}
					for key, value := range tc.fields {
						doc[key] = value
					}
					raw, err := bson.Marshal(doc)
					if err != nil {
						t.Fatal(err)
					}
					var wallet repo.WalletDocument
					if err := bson.Unmarshal(raw, &wallet); err != nil {
						t.Fatal(err)
					}
					return &wallet, nil
				},
			}}
			response, err := s.GetWalletByID(context.Background(), api.GetWalletByIdRequestObject{WalletId: uuid.MustParse(walletID)})
			if err != nil {
				t.Fatal(err)
			}
			recorder := httptest.NewRecorder()
			if err := response.VisitGetWalletByIdResponse(recorder); err != nil {
				t.Fatal(err)
			}
			if recorder.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, tc.want, recorder.Body.String())
			}
			if strings.Contains(recorder.Body.String(), "secret database details") {
				t.Fatalf("internal details leaked: %s", recorder.Body.String())
			}
			if tc.want == http.StatusOK {
				var body map[string]any
				if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				want := map[string]any{
					"id": walletID, "userId": "user", "status": "VALIDATED", "paymentMethodId": "method",
					"creationDate": created, "updateDate": updated, "onboardingChannel": "IO", "version": float64(4),
					"contractId": nil, "validationOperationResult": nil, "validationOperationType": nil, "validationErrorCode": nil,
					"errorReason": nil, "ttl": nil, "deactivationRetryCount": nil, "details": nil,
					"applications": []any{}, "clients": map[string]any{},
				}
				if err := json.Unmarshal([]byte(tc.wantFields), &want); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(body, want) {
					t.Fatalf("unexpected wallet payload: %s", recorder.Body.String())
				}
				if err := spec.Components.Schemas["Wallet"].Value.VisitJSON(body); err != nil {
					t.Fatalf("response does not match OpenAPI: %v", err)
				}
			}
		})
	}
}
