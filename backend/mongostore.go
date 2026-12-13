package main

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type mongoStore struct {
	client   *mongo.Client
	boloes   *mongo.Collection
	players  *mongo.Collection
	settings *mongo.Collection // used only by older versions; read during migration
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
	s := &mongoStore{client: client, boloes: d.Collection("boloes"), players: d.Collection("players"), settings: d.Collection("settings")}
	_, err = s.players.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "token", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "bolao_id", Value: 1}, {Key: "created_at", Value: 1}}},
	})
	return s, err
}

func notFound(err error) error {
	if errors.Is(err, mongo.ErrNoDocuments) {
		return ErrNotFound
	}
	return err
}

func (s *mongoStore) ListBoloes(ctx context.Context) ([]Bolao, error) {
	cur, err := s.boloes.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "start_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	var out []Bolao
	return out, cur.All(ctx, &out)
}

func (s *mongoStore) GetBolao(ctx context.Context, id string) (Bolao, error) {
	var b Bolao
	err := s.boloes.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&b)
	return b, notFound(err)
}

func (s *mongoStore) SaveBolao(ctx context.Context, b Bolao) error {
	_, err := s.boloes.ReplaceOne(ctx, bson.D{{Key: "_id", Value: b.ID}}, b, options.Replace().SetUpsert(true))
	return err
}

func (s *mongoStore) CreatePlayer(ctx context.Context, p Player) error {
	_, err := s.players.InsertOne(ctx, p)
	return err
}

func (s *mongoStore) ListPlayers(ctx context.Context, bolaoID string) ([]Player, error) {
	cur, err := s.players.Find(ctx, bson.D{{Key: "bolao_id", Value: bolaoID}}, options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	var out []Player
	return out, cur.All(ctx, &out)
}

func (s *mongoStore) PlayerByToken(ctx context.Context, token string) (Player, error) {
	var p Player
	err := s.players.FindOne(ctx, bson.D{{Key: "token", Value: token}}).Decode(&p)
	return p, notFound(err)
}

func (s *mongoStore) SetStatus(ctx context.Context, id string, st Status) (Player, error) {
	var p Player
	err := s.players.FindOneAndUpdate(ctx,
		bson.D{{Key: "_id", Value: id}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "status", Value: st}, {Key: "updated_at", Value: time.Now()}}}},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&p)
	return p, notFound(err)
}

func (s *mongoStore) UpdateBet(ctx context.Context, id, name, phone string, numbers []int) (Player, error) {
	var p Player
	err := s.players.FindOneAndUpdate(ctx,
		bson.D{{Key: "_id", Value: id}},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "name", Value: name}, {Key: "phone", Value: phone}, {Key: "numbers", Value: numbers}, {Key: "updated_at", Value: time.Now()},
		}}},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&p)
	return p, notFound(err)
}

func (s *mongoStore) DeletePlayer(ctx context.Context, id string) (Player, error) {
	var p Player
	err := s.players.FindOneAndDelete(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&p)
	return p, notFound(err)
}

func (s *mongoStore) Draw(ctx context.Context, bolaoID string, at time.Time) error {
	res, err := s.boloes.UpdateOne(ctx, bson.D{{Key: "_id", Value: bolaoID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "closed", Value: true}, {Key: "drawn_at", Value: at}}}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	_, err = s.players.UpdateMany(ctx,
		bson.D{
			{Key: "bolao_id", Value: bolaoID},
			{Key: "status", Value: bson.D{{Key: "$in", Value: bson.A{StatusPendente, StatusAguardando}}}},
		},
		bson.D{{Key: "$set", Value: bson.D{{Key: "status", Value: StatusNegado}, {Key: "updated_at", Value: at}}}},
	)
	return err
}

func (s *mongoStore) Reopen(ctx context.Context, bolaoID string) error {
	res, err := s.boloes.UpdateOne(ctx, bson.D{{Key: "_id", Value: bolaoID}},
		bson.D{
			{Key: "$set", Value: bson.D{{Key: "closed", Value: false}}},
			{Key: "$unset", Value: bson.D{{Key: "drawn_at", Value: ""}}},
		})
	if err == nil && res.MatchedCount == 0 {
		return ErrNotFound
	}
	return err
}

func (s *mongoStore) Migrate(ctx context.Context, def Bolao) (bool, error) {
	n, err := s.boloes.CountDocuments(ctx, bson.D{})
	if err != nil || n > 0 {
		return false, err
	}
	// Carry over the open/closed state kept by the single-bolão version.
	var old struct {
		Closed  bool       `bson:"closed"`
		DrawnAt *time.Time `bson:"drawn_at"`
	}
	if err := s.settings.FindOne(ctx, bson.D{{Key: "_id", Value: "bolao"}}).Decode(&old); err == nil {
		def.Closed, def.DrawnAt = old.Closed, old.DrawnAt
	} else if !errors.Is(err, mongo.ErrNoDocuments) {
		return false, err
	}
	if err := s.SaveBolao(ctx, def); err != nil {
		return false, err
	}
	_, err = s.players.UpdateMany(ctx,
		bson.D{{Key: "$or", Value: bson.A{
			bson.D{{Key: "bolao_id", Value: bson.D{{Key: "$exists", Value: false}}}},
			bson.D{{Key: "bolao_id", Value: ""}},
		}}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "bolao_id", Value: def.ID}}}},
	)
	return true, err
}
