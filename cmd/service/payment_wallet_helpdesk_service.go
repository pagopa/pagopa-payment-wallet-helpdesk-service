package service

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/mongo"
	api "pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/app/api"
	wallet "pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/app/wallet_service"
	repo "pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/repository"
)

type paymentWalletRepository interface {
	GetWallets(string, *string, *string, context.Context) ([]repo.WalletModel, error)
	GetWalletByID(context.Context, string) (*repo.WalletDocument, error)
	DeleteWalletByID(context.Context, string) (bool, error)
}

type PaymentWalletHelpdeskService struct {
	paymentWalletRepository    paymentWalletRepository
	paymentWalletServiceClient *wallet.ClientWithResponses
}

func NewPaymentWalletHelpdeskService(db *mongo.Client, wallet *wallet.ClientWithResponses) *PaymentWalletHelpdeskService {
	return &PaymentWalletHelpdeskService{
		paymentWalletRepository:    repo.NewPaymentWalletRepository(db),
		paymentWalletServiceClient: wallet,
	}
}

func (p *PaymentWalletHelpdeskService) DeleteWallet(ctx context.Context, request api.DeleteWalletRequestObject) (api.DeleteWalletResponseObject, error) {
	r, err := p.paymentWalletServiceClient.DeactivateContractByWalletIdWithResponse(ctx, request.WalletId)

	switch {
	case err != nil:
		log.Printf("Error deactivating wallet contract: %v", err)
		return api.DeleteWallet500JSONResponse(p.buildProblemJSON(http.StatusInternalServerError, "Error deactivating wallet contract", "Unable to deactivate wallet contract")), nil
	case r.StatusCode() == http.StatusNotFound:
		log.Printf("Error deactivating wallet contract because the wallet is missing")
		return api.DeleteWallet404JSONResponse(p.buildProblemJSON(http.StatusNotFound, "Error deactivating wallet contract", "Wallet not found")), nil
	case r.StatusCode() == http.StatusConflict:
		log.Printf("Error deactivating wallet contract because it is VALIDATED")
		return api.DeleteWallet409JSONResponse(p.buildProblemJSON(http.StatusConflict, "Error deactivating wallet contract", "Wallet is VALIDATED")), nil
	case r.StatusCode() != http.StatusNoContent:
		log.Printf("Error deactivating wallet contract: %v", r.GetBody())
		return api.DeleteWallet502JSONResponse(p.buildProblemJSON(http.StatusBadGateway, "Error deactivating wallet contract", "Error received as response to wallet contract deactivation")), nil
	}

	deleted, err := p.paymentWalletRepository.DeleteWalletByID(ctx, request.WalletId.String())
	if err != nil {
		log.Printf("Error deleting wallet: %v", err)
		return api.DeleteWallet500JSONResponse(p.buildProblemJSON(500, "Unable to delete wallet", "Error while deleting wallet")), nil
	}

	log.Printf("Deletion completed with result [%t] for wallet [%s]", deleted, request.WalletId)
	return api.DeleteWallet204Response{}, nil
}

func (p *PaymentWalletHelpdeskService) SearchWallets(c context.Context, request api.GetWalletsByUserIdRequestObject) (api.GetWalletsByUserIdResponseObject, error) {
	userID := request.UserId
	walletStatus := request.Params.Status
	walletType := request.Params.Type
	log.Printf("Searching wallet for input request parameters: %v", request)
	wallets, err := p.paymentWalletRepository.GetWallets(userID, (*string)(walletStatus), (*string)(walletType), c)
	if err != nil {
		log.Printf("error searching for wallets: [%v]", err)
		return api.GetWalletsByUserId500JSONResponse(p.buildProblemJSON(500, "Error searching wallets", fmt.Sprintf("%v", err))), err

	}
	if len(wallets) == 0 {
		log.Print("No wallet found for input searching parameters")
		return api.GetWalletsByUserId404JSONResponse(p.buildProblemJSON(404, "Error searching wallets", "No wallet found")), err
	}
	walletDetailsDto := make([]api.WalletDetail, 0, len(wallets))
	for _, wallet := range wallets {
		walletDetailsDto = append(walletDetailsDto, toWalletDetail(wallet))
	}
	return api.GetWalletsByUserId200JSONResponse{
		Wallets: walletDetailsDto,
	}, err
}

func (p *PaymentWalletHelpdeskService) GetWalletByID(ctx context.Context, request api.GetWalletByIdRequestObject) (api.GetWalletByIdResponseObject, error) {
	wallet, err := p.paymentWalletRepository.GetWalletByID(ctx, request.WalletId.String())
	if err != nil {
		return walletLookupFailure(request.WalletId, err), nil
	}
	if wallet == nil {
		return api.GetWalletById404JSONResponse(p.buildProblemJSON(404, "Error searching wallets", "No wallet found for input search criteria")), nil
	}
	result, err := toFullWallet(request.WalletId, *wallet)
	if err != nil {
		return walletLookupFailure(request.WalletId, err), nil
	}
	return api.GetWalletById200JSONResponse(result), nil
}

func walletLookupFailure(id api.WalletId, err error) api.GetWalletById500JSONResponse {
	log.Printf("error retrieving wallet [%s]: [%v]", id, err)
	status := int32(500)
	title, detail := "Error retrieving wallet", "Unable to retrieve wallet"
	return api.GetWalletById500JSONResponse{Status: &status, Title: &title, Detail: &detail}
}

func toFullWallet(id api.WalletId, wallet repo.WalletDocument) (api.Wallet, error) {
	created, updated, err := parseWalletDates(wallet.CreationDate, wallet.UpdateDate)
	if err != nil {
		return api.Wallet{}, err
	}
	details, err := toFullWalletDetails(wallet.Details)
	if err != nil {
		return api.Wallet{}, err
	}
	applications := make([]api.WalletApplication, 0, len(wallet.Applications))
	for _, app := range wallet.Applications {
		created, updated, err := parseWalletDates(app.CreationDate, app.UpdateDate)
		if err != nil {
			return api.Wallet{}, fmt.Errorf("application %q: %w", app.ID, err)
		}
		metadata := app.Metadata
		if metadata == nil {
			metadata = map[string]*string{}
		}
		applications = append(applications, api.WalletApplication{
			Id: app.ID, Status: app.Status, CreationDate: created, UpdateDate: updated, Metadata: metadata,
		})
	}
	clients := make(map[string]api.WalletClient, len(wallet.Clients))
	for id, client := range wallet.Clients {
		clients[id] = api.WalletClient{Status: client.Status}
	}
	return api.Wallet{
		Id: id, UserId: wallet.UserID, Status: wallet.Status, PaymentMethodId: wallet.PaymentMethodID,
		ContractId: wallet.ContractID, ValidationOperationResult: wallet.ValidationOperationResult,
		ValidationOperationType: wallet.ValidationOperationType, ValidationErrorCode: wallet.ValidationErrorCode,
		ErrorReason: wallet.ErrorReason, Applications: applications, Details: details, Clients: clients,
		Version: wallet.Version, CreationDate: created, UpdateDate: updated, OnboardingChannel: wallet.OnboardingChannel,
		Ttl: wallet.TTL, DeactivationRetryCount: wallet.DeactivationRetryCount,
	}, nil
}

func parseWalletDates(creationDate, updateDate string) (time.Time, time.Time, error) {
	created, err := time.Parse(time.RFC3339Nano, creationDate)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid creationDate: %w", err)
	}
	updated, err := time.Parse(time.RFC3339Nano, updateDate)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid updateDate: %w", err)
	}
	return created, updated, nil
}

func toFullWalletDetails(details *repo.WalletDetailsDocument) (*api.Wallet_Details, error) {
	if details == nil {
		return nil, nil
	}
	result := new(api.Wallet_Details)
	switch details.GetDetailType() {
	case "CARDS":
		return result, result.FromWalletCardDetails(api.WalletCardDetails{
			Type: api.WalletCardDetailsTypeCARDS, Bin: details.Bin, LastFourDigits: details.LastFourDigits,
			ExpiryDate: details.ExpiryDate, Brand: details.Brand, PaymentInstrumentGatewayId: details.PaymentInstrumentGatewayID,
		})
	case "PAYPAL":
		return result, result.FromWalletPayPalDetails(api.WalletPayPalDetails{
			MaskedEmail: details.MaskedEmail, PspId: details.PSPID, PspBusinessName: details.PSPBusinessName,
		})
	default:
		return nil, fmt.Errorf("unsupported wallet details class: %q", details.ClassDiscriminatorField)
	}
}

func toWalletDetail(wallet repo.WalletModel) api.WalletDetail {
	applications := make([]api.WalletApplicationInfo, 0, len(wallet.Applications))
	for _, application := range wallet.Applications {
		applications = append(applications, api.WalletApplicationInfo{
			Name:   application.ID,
			Status: api.WalletApplicationStatus(application.Status),
		})
	}
	id, err := uuid.Parse(wallet.ID)
	if err != nil {
		log.Printf("wallet id [%s] is not a valid UUID: %v", wallet.ID, err)
	}
	return api.WalletDetail{
		Id:                id,
		OnboardingChannel: wallet.OnboardingChannel,
		Status:            wallet.Status,
		Type:              api.WalletType(wallet.Details.GetDetailType()),
		Applications:      applications,
	}
}

func (p *PaymentWalletHelpdeskService) buildProblemJSON(httpErrorCode int32, errorTitle string, errorCause string) api.ProblemJson {
	detail := fmt.Sprintf("error: [%v]", errorCause)
	return api.ProblemJson{
		Detail: &detail,
		Status: &httpErrorCode,
		Title:  &errorTitle,
	}
}
