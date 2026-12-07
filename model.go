package mongodb

import (
	"go.mongodb.org/mongo-driver/v2/bson"
	"time"
)

// ObjectIDModel is an optional embedded model for collections with BSON ObjectIDs.
// Assign timestamps explicitly in application code; no implicit hooks are run.
type ObjectIDModel struct {
	ID        bson.ObjectID `bson:"_id,omitempty" json:"id"`
	CreatedAt time.Time     `bson:"created_at" json:"created_at"`
	UpdatedAt time.Time     `bson:"updated_at" json:"updated_at"`
}

// ParseID parses a hexadecimal MongoDB ObjectID. String/UUID keys can be used directly.
func ParseID(value string) (bson.ObjectID, error) { return bson.ObjectIDFromHex(value) }
