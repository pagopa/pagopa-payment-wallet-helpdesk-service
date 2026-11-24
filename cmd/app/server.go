package main

import (
	"context"
	_ "embed"
	"net/http"

	"github.com/gin-gonic/gin"

	api "pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/app/api"
	service "pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/service"
)

//go:embed version.txt
var version string

type Server struct {
	paymentWalletHelpdeskService   *service.PaymentWalletHelpdeskService
	contractDeactivationDlqService *service.ContractDeactivationDlqService
}

var _ api.StrictServerInterface = (*Server)(nil)

func newServerHandler(server api.StrictServerInterface) api.ServerInterface {
	// Preserve the pre-upgrade error responses and Gin error logging.
	return api.NewStrictHandlerWithOptions(server, nil, api.StrictGinServerOptions{
		HandlerErrorFunc: func(ctx *gin.Context, err error) {
			ctx.Error(err)
			ctx.Status(http.StatusInternalServerError)
		},
		ResponseErrorHandlerFunc: func(ctx *gin.Context, err error) {
			ctx.Error(err)
		},
	})
}

func (*Server) GetServiceInfo(_ context.Context, _ api.GetServiceInfoRequestObject) (api.GetServiceInfoResponseObject, error) {
	return api.GetServiceInfo200JSONResponse{Version: version}, nil
}

func (s *Server) GetWalletsByUserId(c context.Context, params api.GetWalletsByUserIdRequestObject) (api.GetWalletsByUserIdResponseObject, error) {
	return s.paymentWalletHelpdeskService.SearchWallets(c, params)
}

func (s *Server) GetWalletById(ctx context.Context, request api.GetWalletByIdRequestObject) (api.GetWalletByIdResponseObject, error) {
	return s.paymentWalletHelpdeskService.GetWalletByID(ctx, request)
}

func (s *Server) ResetWalletDeactivationRetryCount(ctx context.Context, request api.ResetWalletDeactivationRetryCountRequestObject) (api.ResetWalletDeactivationRetryCountResponseObject, error) {
	return s.paymentWalletHelpdeskService.ResetDeactivationRetryCount(ctx, request)
}

//lint:ignore ST1003 Method name must match the generated OpenAPI interface.
func (s *Server) GetWalletContractIdDeactivationDlq(ctx context.Context, request api.GetWalletContractIdDeactivationDlqRequestObject) (api.GetWalletContractIdDeactivationDlqResponseObject, error) {
	return s.contractDeactivationDlqService.Search(ctx, request)
}

func (s *Server) GetWalletContractIdDeactivation(ctx context.Context, request api.GetWalletContractIdDeactivationRequestObject) (api.GetWalletContractIdDeactivationResponseObject, error) {
	return s.contractDeactivationDlqService.GetDeactivation(ctx, request)
}
