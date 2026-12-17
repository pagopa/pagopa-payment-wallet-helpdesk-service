package repository

import (
	"context"
	"errors"
	"fmt"
	"log"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	utils "pagopa.it/pagopa-payment-wallet-helpdesk-service/cmd/utils"
)

const PaymentWalletWalletsCollectionNameEnvKey = "PAYMENT_WALLET_WALLETS_COLLECTION_NAME"

const PaymentWalletDBNameEnvKey = "MONGO_DB_NAME"

type PaymentWalletRepository struct {
	collection *mongo.Collection
}

func NewPaymentWalletRepository(db *mongo.Client) *PaymentWalletRepository {
	return &PaymentWalletRepository{
		collection: db.Database(utils.GetEnvVariableOrDefault(PaymentWalletDBNameEnvKey, "wallet")).Collection(utils.GetEnvVariableOrDefault(PaymentWalletWalletsCollectionNameEnvKey, "payment-wallets")),
	}
}

func (p *PaymentWalletRepository) ResetDeactivationRetryCount(ctx context.Context, walletID string) (bool, error) {
	result, err := p.collection.UpdateOne(ctx,
		bson.M{"_id": walletID},
		bson.M{"$set": bson.M{"deactivationRetryCount": 0}},
	)
	if err != nil {
		return false, fmt.Errorf("error resetting wallet deactivation retry count: %w", err)
	}
	return result.MatchedCount > 0, nil
}

func (p *PaymentWalletRepository) DeleteWalletByID(ctx context.Context, walletID string) (bool, error) {
	result, err := p.collection.DeleteOne(ctx,
		bson.M{"_id": walletID},
	)
	if err != nil {
		return false, fmt.Errorf("error deleting wallet: %w", err)
	}
	return result.DeletedCount > 0, nil
}

func (p *PaymentWalletRepository) GetWalletByID(ctx context.Context, walletID string) (*WalletDocument, error) {
	var wallet WalletDocument
	err := p.collection.FindOne(ctx, bson.M{"_id": walletID}).Decode(&wallet)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error retrieving wallet by id: %w", err)
	}
	return &wallet, nil
}

func (p *PaymentWalletRepository) GetWallets(userID string, walletStatus *string, walletType *string, ctx context.Context) ([]WalletModel, error) {
	var wallets []WalletModel
	filter := make(bson.D, 0)
	filter = append(filter, bson.E{Key: "userId", Value: userID})
	if walletStatus != nil {
		filter = append(filter, bson.E{Key: "status", Value: *walletStatus})
	}
	if walletType != nil {
		classDiscriminatorField := PaymentWalletDiscriminatorMap[*walletType]
		log.Printf("Wallet type: [%s], mapped to discriminator class value: [%s]", *walletType, classDiscriminatorField)
		filter = append(filter, bson.E{Key: "details._class", Value: classDiscriminatorField})
	}
	cursor, err := p.collection.Find(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("error performing query searching for wallets: %v", err)
	}
	err = cursor.All(ctx, &wallets)
	if err != nil {
		return nil, fmt.Errorf("error while decoding retrived wallets: %v", err)
	}
	log.Printf("Found walles for filter: [%v] -> [%d]", filter, len(wallets))
	return wallets, nil
}
