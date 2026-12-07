// Package examples demonstrates using the package from a Laravel request or job.
package examples

import (
	"context"
	mongodb "github.com/abdulsalamalkhatib96/laravel-go-mongodb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type Wallet struct {
	ID       bson.ObjectID   `bson:"_id,omitempty" json:"id"`
	Currency string          `bson:"currency" json:"currency"`
	Balance  bson.Decimal128 `bson:"balance" json:"-"`
}

func Wallets(ctx context.Context) ([]Wallet, error) {
	repo, err := mongodb.Collection[Wallet](mongodb.From(ctx), "wallets")
	if err != nil {
		return nil, err
	}
	return repo.Query().Where("currency", "AED").OrderBy("_id", 1).Limit(50).Get(ctx)
}
