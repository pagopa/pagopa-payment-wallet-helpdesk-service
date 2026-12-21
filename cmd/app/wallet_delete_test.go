package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"go.mongodb.org/mongo-driver/mongo/readpref"

	"pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/app/api"
	"pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/app/wallet_service"
	repo "pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/repository"
	"pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/service"
)

func TestDeleteWalletRequestValidation(t *testing.T) {
	validator, err := newRequestValidator("../../api-spec/api.yaml")
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(validator)
	router.DELETE("/helpdesk/wallets/:walletId", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	for _, tc := range []struct {
		id   string
		want int
	}{
		{"00000000-0000-4000-8000-000000000001", http.StatusNoContent},
		{"not-a-uuid", http.StatusBadRequest},
		{"00000000000040008000000000000001", http.StatusBadRequest},
		{"00000000-0000-4000-8000-00000000000A", http.StatusBadRequest},
	} {
		t.Run(tc.id, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete,
				"/helpdesk/wallets/"+tc.id, nil))
			if recorder.Code != tc.want {
				t.Fatalf("want %d, got %d: %s", tc.want, recorder.Code, recorder.Body.String())
			}
			if tc.want >= 400 {
				assertDeleteProblem(t, recorder, tc.want)
			}
		})
	}
}

func TestDeleteWalletHTTPIntegration(t *testing.T) {
	uri := os.Getenv("MONGO_INTEGRATION_URI")
	if uri == "" {
		t.Skip("set MONGO_INTEGRATION_URI to run MongoDB integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("delete_http_test_" + uuid.NewString())
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if err := db.Drop(cleanup); err != nil {
			t.Error(err)
		}
		if err := client.Disconnect(cleanup); err != nil {
			t.Error(err)
		}
	})
	if err := client.Ping(ctx, readpref.Primary()); err != nil {
		t.Fatal(err)
	}
	t.Setenv(repo.PaymentWalletDBNameEnvKey, db.Name())
	t.Setenv(repo.PaymentWalletWalletsCollectionNameEnvKey, "payment-wallets")
	router := deleteWalletRouter(t, client)
	wallets := db.Collection("payment-wallets")
	const otherID = "00000000-0000-4000-8000-000000000099"
	other := bson.M{"_id": otherID, "deactivationRetryCount": int32(7)}
	if _, err := wallets.InsertOne(ctx, other); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id     string
		name   string
		status string
		count  interface{}
	}{
		{"00000000-0000-0000-0000-000000000001", "Unauthorized", "ERROR", int32(0)},
		{"00000000-0000-0000-0000-000000000002", "Not found", "ERROR", int32(1)},
		{"00000000-0000-0000-0000-000000000003", "To be deleted", "ERROR", int32(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			document := bson.M{
				"_id": tc.id, "userId": "user", "status": tc.status,
				"contractId": "contract", "details": bson.M{"untouched": "value"},
			}
			if tc.count != nil {
				document["deactivationRetryCount"] = tc.count
			}
			if _, err := wallets.InsertOne(ctx, document); err != nil {
				t.Fatal(err)
			}
			recorder := httptest.NewRecorder()

			switch tc.name {
			case "Unauthorized":
				router.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete,
					"/helpdesk/wallets/"+tc.id, nil))
				assertDeleteProblem(t, recorder, http.StatusUnauthorized)

				count, err := wallets.CountDocuments(ctx, bson.M{"_id": tc.id})
				if err == nil && count == 0 {
					t.Fatalf("wallet must not be deleted if unauthorized: count=%d, error=%v", count, err)
				}
			case "Not found":
				req := authenticatedRequest(http.MethodDelete, "/helpdesk/wallets/"+tc.id)

				router.ServeHTTP(recorder, req)
				assertDeleteProblem(t, recorder, http.StatusNotFound)
				count, err := wallets.CountDocuments(ctx, bson.M{"_id": tc.id})
				if err == nil && count == 0 {
					t.Fatalf("wallet must not be deleted if not found: count=%d, error=%v", count, err)
				}
			case "To be deleted":
				router.ServeHTTP(recorder, authenticatedRequest(http.MethodDelete,
					"/helpdesk/wallets/"+tc.id))
				assertDeleteProblem(t, recorder, http.StatusNoContent)
				count, err := wallets.CountDocuments(ctx, bson.M{"_id": tc.id})
				if err == nil && count == 1 {
					t.Fatalf("wallet must be deleted if happy path: count=%d, error=%v", count, err)
				}
			}
		})
	}
}

func TestDeleteWalletDatabaseFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	mongoClient, err := mongo.Connect(ctx, options.Client().ApplyURI("mongodb://localhost:27017"))
	if err != nil {
		t.Fatal(err)
	}
	if err := mongoClient.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}

	router := deleteWalletRouter(t, mongoClient)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, authenticatedRequest(http.MethodDelete,
		"/helpdesk/wallets/00000000-0000-4000-8000-000000000001"))
	assertDeleteProblem(t, recorder, http.StatusInternalServerError)
	if strings.Contains(recorder.Body.String(), "disconnected") {
		t.Fatalf("internal database error leaked: %s", recorder.Body.String())
	}
}

func deleteWalletRouter(t *testing.T, mongo *mongo.Client) *gin.Engine {
	t.Helper()
	setTestAPIKeys(t)
	mockedWalletService := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		regex := "/wallets/[^/]+/contract"
		match, err := regexp.MatchString(regex, r.URL.Path)
		if err != nil {
			t.Errorf("Unable to compile regexp")
		}
		if !match {
			t.Errorf("Expected to request '%s', got: %s", regex, r.URL.Path)
		}

		if strings.Contains(r.URL.Path, "00000000-0000-0000-0000-000000000002") {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"title":"Wallet not found","status":404,"detail":"Error deactivating wallet contract"}`))
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	walletClient, err := wallet_service.NewClientWithResponses(
		mockedWalletService.URL,
		wallet_service.WithHTTPClient(mockedWalletService.Client()),
	)
	if err != nil {
		t.Fatalf("Unable to initialize wallet client!: %v", err)
	}
	router, err := newRouter(&Server{
		paymentWalletHelpdeskService: service.NewPaymentWalletHelpdeskService(mongo, walletClient),
	}, "../../api-spec/api.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return router
}

func assertDeleteProblem(t *testing.T, recorder *httptest.ResponseRecorder, status int) {
	t.Helper()
	if recorder.Code != status {
		t.Fatalf("want %d, got %d: %s (headers: %v)", status, recorder.Code, recorder.Body.String(), recorder.Header())
	}

	if recorder.Code != http.StatusNoContent || recorder.Body.Len() != 0 {
		t.Logf("Body is %v", recorder.Body)
		var problem api.ProblemJson
		if err := json.Unmarshal(recorder.Body.Bytes(), &problem); err != nil ||
			problem.Status == nil || int(*problem.Status) != status ||
			problem.Title == nil || *problem.Title == "" || problem.Detail == nil || *problem.Detail == "" {
			t.Fatalf("want typed %d problem, got %s", status, recorder.Body.String())
		}
	}
}
