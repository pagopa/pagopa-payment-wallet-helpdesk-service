package repository

var PaymentWalletDiscriminatorMap = map[string]string{
	"CARDS":  "it.pagopa.wallet.documents.wallets.details.CardDetails",
	"PAYPAL": "it.pagopa.wallet.documents.wallets.details.PayPalDetails",
}

var reverseLookupMap = func() map[string]string {
	mapping := make(map[string]string)
	for k, v := range PaymentWalletDiscriminatorMap {
		mapping[v] = k
	}
	return mapping
}

// WalletDetailsModel wallet details model: only the needed fields are extracted from DB
type WalletDetailsModel struct {
	ClassDiscriminatorField string `json:"_class" bson:"_class"`
}

// ApplicationModel application model: only the needed fields are extracted from DB
type ApplicationModel struct {
	ID     string `json:"_id" bson:"_id"`
	Status string `json:"status" bson:"status"`
}

// WalletModel wallet structure interface: only the needed fields are extracted from DB
type WalletModel struct {
	ID                string             `json:"_id" bson:"_id"`
	UserID            string             `json:"userId" bson:"userId"`
	Status            string             `json:"status" bson:"status"`
	OnboardingChannel string             `json:"onboardingChannel" bson:"onboardingChannel"`
	Details           WalletDetailsModel `json:"details" bson:"details"`
	Applications      []ApplicationModel `json:"applications" bson:"applications"`
}

func (model *WalletDetailsModel) GetDetailType() string {
	return reverseLookupMap()[model.ClassDiscriminatorField]
}

// WalletDocument is the full payment-wallets record used for lookup by ID.
type WalletDocument struct {
	ID                        string                          `bson:"_id"`
	UserID                    string                          `bson:"userId"`
	Status                    string                          `bson:"status"`
	PaymentMethodID           string                          `bson:"paymentMethodId"`
	ContractID                *string                         `bson:"contractId"`
	ValidationOperationResult *string                         `bson:"validationOperationResult"`
	ValidationOperationType   *string                         `bson:"validationOperationType"`
	ValidationErrorCode       *string                         `bson:"validationErrorCode"`
	ErrorReason               *string                         `bson:"errorReason"`
	Applications              []WalletApplicationDocument     `bson:"applications"`
	Details                   *WalletDetailsDocument          `bson:"details"`
	Clients                   map[string]WalletClientDocument `bson:"clients"`
	Version                   int32                           `bson:"version"`
	CreationDate              string                          `bson:"creationDate"`
	UpdateDate                string                          `bson:"updateDate"`
	OnboardingChannel         string                          `bson:"onboardingChannel"`
	TTL                       *int32                          `bson:"ttl"`
	DeactivationRetryCount    *int32                          `bson:"deactivationRetryCount"`
}

type WalletApplicationDocument struct {
	ApplicationModel `bson:",inline"`
	CreationDate     string             `bson:"creationDate"`
	UpdateDate       string             `bson:"updateDate"`
	Metadata         map[string]*string `bson:"metadata"`
}

type WalletClientDocument struct {
	Status string `bson:"status"`
}

type WalletDetailsDocument struct {
	WalletDetailsModel         `bson:",inline"`
	Bin                        string  `bson:"bin"`
	LastFourDigits             string  `bson:"lastFourDigits"`
	ExpiryDate                 string  `bson:"expiryDate"`
	Brand                      string  `bson:"brand"`
	PaymentInstrumentGatewayID string  `bson:"paymentInstrumentGatewayId"`
	MaskedEmail                *string `bson:"maskedEmail"`
	PSPID                      string  `bson:"pspId"`
	PSPBusinessName            string  `bson:"pspBusinessName"`
}
