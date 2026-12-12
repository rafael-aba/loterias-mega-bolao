package main

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const roundID = "bolao"

type mongoStore struct {
	client   *mongo.Client
	players  *mongo.Collection
	settings *mongo.Collection
}

func newMongoStore(ctx context.Context, uri, db string) (*mongoStore, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		return nil, err
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := client.Ping(pctx, nil); err != nil {
		return nil, err
	}
	d := client.Database(db)
	s := &mongoStore{client: client, players: d.Collection("players"), settings: d.Collection("settings")}
	_, err = s.players.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "token", Value: 1}},
		Options: options.Index().SetUnique(true),
	})
	return s, err
}

func (s *mongoStore) CreatePlayer(ctx context.Context, p Player) error {
	_, err := s.players.InsertOne(ctx, p)
	return err
}

func (s *mongoStore) ListPlayers(ctx context.Context) ([]Player, error) {
	cur, err := s.players.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var out []Player
	return out, cur.All(ctx, &out)
}

func (s *mongoStore) PlayerByToken(ctx context.Context, token string) (Player, error) {
	var p Player
	err := s.players.FindOne(ctx, bson.D{{Key: "token", Value: token}}).Decode(&p)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return p, ErrNotFound
	}
	return p, err
}

func (s *mongoStore) SetStatus(ctx context.Context, id string, st Status) (Player, error) {
	var p Player
	err := s.players.FindOneAndUpdate(ctx,
		bson.D{{Key: "_id", Value: id}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "status", Value: st}, {Key: "updated_at", Value: time.Now()}}}},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&p)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return p, ErrNotFound
	}
	return p, err
}

func (s *mongoStore) DeletePlayer(ctx context.Context, id string) (Player, error) {
	var p Player
	err := s.players.FindOneAndDelete(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&p)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return p, ErrNotFound
	}
	return p, err
}

func (s *mongoStore) Round(ctx context.Context) (Round, error) {
	var r Round
	err := s.settings.FindOne(ctx, bson.D{{Key: "_id", Value: roundID}}).Decode(&r)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Round{}, nil
	}
	return r, err
}

func (s *mongoStore) setRound(ctx context.Context, r Round) error {
	_, err := s.settings.ReplaceOne(ctx, bson.D{{Key: "_id", Value: roundID}}, r, options.Replace().SetUpsert(true))
	return err
}

func (s *mongoStore) Draw(ctx context.Context, at time.Time) error {
	if err := s.setRound(ctx, Round{Closed: true, DrawnAt: &at}); err != nil {
		return err
	}
	_, err := s.players.UpdateMany(ctx,
		bson.D{{Key: "status", Value: bson.D{{Key: "$in", Value: bson.A{StatusPendente, StatusAguardando}}}}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "status", Value: StatusNegado}, {Key: "updated_at", Value: at}}}},
	)
	return err
}

func (s *mongoStore) Reopen(ctx context.Context) error {
	return s.setRound(ctx, Round{})
}
