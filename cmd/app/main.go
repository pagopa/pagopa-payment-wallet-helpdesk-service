package main

import (
	"context"
	"log"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/gin-gonic/gin"

	"net/http"

	"pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/app/api"
	"pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/app/wallet_service"
	DB "pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/cosmosdb"
	service "pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/service"
	"pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/utils"
)

func main() {
	cosmosdb, err := DB.GetMongoClient()
	if err != nil {
		log.Fatalf("Unable to get mongo client: %v", err)
	}
	defer DB.CloseMongoClient()
	validatorPath, err := filepath.Abs("./api-spec/api.yaml")
	if err != nil {
		log.Fatalf("Unable to get path to api spec!: %v", err)
	}

	path, err := utils.GetEnvVariable("PAYMENT_WALLET_SERVICE_BASE_PATH")
	if err != nil {
		log.Fatalf("Unable to obtain wallet service base path from env vars")
	}

	apiKey, err := utils.GetEnvVariable("PAYMENT_WALLET_SERVICE_API_KEY")
	if err != nil {
		log.Fatalf("Unable to obtain wallet service api key")
	}

	walletClient, err := wallet_service.NewClientWithResponses(
		*path,
		wallet_service.WithHTTPClient(&http.Client{
			Timeout: 10 * time.Second,
		}),
		wallet_service.WithRequestEditorFn(func(ctx context.Context, req *http.Request) error {
			req.Header.Set("x-api-key", *apiKey)
			return nil
		}),
	)
	if err != nil {
		log.Fatalf("Unable to initialize wallet client!: %v", err)
	}

	paymentWalletHelpdeskService := service.NewPaymentWalletHelpdeskService(
		cosmosdb,
		walletClient,
	)
	r, err := newRouter(&Server{
		paymentWalletHelpdeskService:   paymentWalletHelpdeskService,
		contractDeactivationDlqService: service.NewContractDeactivationDlqService(cosmosdb),
	}, validatorPath)
	if err != nil {
		log.Fatalf("Unable to configure HTTP router: %v", err)
	}

	s := &http.Server{
		Handler: r,
		Addr:    "0.0.0.0:8080",
	}

	log.Fatal(s.ListenAndServe())
}

func newRouter(server api.StrictServerInterface, validatorPath string) (*gin.Engine, error) {
	apiKeyFilter, err := newAPIKeyFilter()
	if err != nil {
		return nil, err
	}
	validator, err := newRequestValidator(validatorPath)
	if err != nil {
		return nil, err
	}
	router := gin.New()
	router.Use(gin.Logger(), gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, recovered any) {
		// Gin's default recovery dumps request headers, including x-api-key.
		log.Printf("Recovered HTTP handler panic: %v\n%s", recovered, debug.Stack())
		c.AbortWithStatus(http.StatusInternalServerError)
	}))
	router.Use(apiKeyFilter, validator)
	api.RegisterHandlers(router, newServerHandler(server))
	return router, nil
}
