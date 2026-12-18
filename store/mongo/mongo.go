//go:build !nomongo

package mongo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/jbltx/master-server/store"
	"github.com/jbltx/master-server/valve"
)

const (
	serversCollection    = "game-servers"
	challengesCollection = "challenges"

	heartbeatField = "lastHeartbeatDate"
	updatedAtField = "updatedAt"

	// indexOptionsConflict is the server error code for an index that
	// already exists with different options.
	indexOptionsConflict = 85
)

func init() {
	store.Register("mongo", Open)
}

type infoDoc struct {
	Protocol  int32  `bson:"protocol"`
	Challenge int32  `bson:"challenge"`
	Players   int32  `bson:"players"`
	Max       int32  `bson:"max"`
	Bots      int32  `bson:"bots"`
	GameDir   string `bson:"gamedir"`
	Map       string `bson:"map"`
	Password  bool   `bson:"password"`
	OS        string `bson:"os"`
	Lan       bool   `bson:"lan"`
	Region    int32  `bson:"region"`
	Type      string `bson:"type"`
	Secure    bool   `bson:"secure"`
	Version   string `bson:"version"`
	Product   string `bson:"product"`
	AppID     int32  `bson:"appid"`
	Tags      string `bson:"gametype"`
	GameData  string `bson:"gamedata"`
	Name      string `bson:"name"`
}

func toInfoDoc(i valve.ServerInfo) infoDoc {
	return infoDoc{
		Protocol: i.Protocol, Challenge: i.Challenge, Players: i.Players, Max: i.Max, Bots: i.Bots,
		GameDir: i.GameDir, Map: i.Map, Password: i.Password, OS: string(i.OS), Lan: i.Lan,
		Region: int32(i.Region), Type: i.Type, Secure: i.Secure, Version: i.Version, Product: i.Product,
		AppID: i.AppID, Tags: i.Tags, GameData: i.GameData, Name: i.Name,
	}
}

func (d infoDoc) info() valve.ServerInfo {
	return valve.ServerInfo{
		Protocol: d.Protocol, Challenge: d.Challenge, Players: d.Players, Max: d.Max, Bots: d.Bots,
		GameDir: d.GameDir, Map: d.Map, Password: d.Password, OS: valve.OperatingSystem(d.OS), Lan: d.Lan,
		Region: valve.Region(d.Region), Type: d.Type, Secure: d.Secure, Version: d.Version, Product: d.Product,
		AppID: d.AppID, Tags: d.Tags, GameData: d.GameData, Name: d.Name,
	}
}

type serverDoc struct {
	ID            int64     `bson:"_id"`
	Endpoint      string    `bson:"endpoint"`
	Info          infoDoc   `bson:"info"`
	LastHeartbeat time.Time `bson:"lastHeartbeatDate"`
}

type challengeDoc struct {
	ID        int64     `bson:"_id"`
	Value     int32     `bson:"value"`
	UpdatedAt time.Time `bson:"updatedAt"`
}

func key(ep valve.Endpoint) int64 { return int64(ep.Key()) }

// Store is a MongoDB implementation of store.Store.
type Store struct {
	client     *mongo.Client
	servers    *mongo.Collection
	challenges *mongo.Collection
	opts       store.Options
}

var _ store.Store = (*Store)(nil)

// Open connects to opts.URL, checks the connection, and ensures the TTL
// indexes of the opts.Name database. opts.URL and opts.Name are required.
func Open(ctx context.Context, opts store.Options) (store.Store, error) {
	if opts.URL == "" {
		return nil, errors.New("mongo: URL is required")
	}
	if opts.Name == "" {
		return nil, errors.New("mongo: database name is required")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(opts.URL))
	if err != nil {
		return nil, fmt.Errorf("mongo: connect: %w", err)
	}
	s, err := setup(ctx, client, opts)
	if err != nil {
		// Disconnect with a fresh context: ctx may be the reason setup failed.
		dctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Disconnect(dctx)
		return nil, err
	}
	return s, nil
}

func setup(ctx context.Context, client *mongo.Client, opts store.Options) (*Store, error) {
	if err := client.Ping(ctx, nil); err != nil {
		return nil, fmt.Errorf("mongo: ping: %w", err)
	}
	db := client.Database(opts.Name)
	s := &Store{
		client:     client,
		servers:    db.Collection(serversCollection),
		challenges: db.Collection(challengesCollection),
		opts:       opts,
	}
	if err := ensureTTL(ctx, db, serversCollection, heartbeatField, opts.HeartbeatExpiration); err != nil {
		return nil, err
	}
	if err := ensureTTL(ctx, db, challengesCollection, updatedAtField, opts.ChallengeExpiration); err != nil {
		return nil, err
	}
	return s, nil
}

// ensureTTL creates a TTL index on field, or updates its expiration with
// collMod when the index exists with a different one.
func ensureTTL(ctx context.Context, db *mongo.Database, coll, field string, ttl time.Duration) error {
	seconds := int32(max(1, (ttl+time.Second-1)/time.Second))
	name := field + "_1"
	model := mongo.IndexModel{
		Keys:    bson.D{{Key: field, Value: 1}},
		Options: options.Index().SetName(name).SetExpireAfterSeconds(seconds),
	}
	_, err := db.Collection(coll).Indexes().CreateOne(ctx, model)
	if err == nil {
		return nil
	}
	var se mongo.ServerError
	if !errors.As(err, &se) || !se.HasErrorCode(indexOptionsConflict) {
		return fmt.Errorf("mongo: create TTL index on %s.%s: %w", coll, field, err)
	}
	cmd := bson.D{
		{Key: "collMod", Value: coll},
		{Key: "index", Value: bson.D{
			{Key: "keyPattern", Value: bson.D{{Key: field, Value: 1}}},
			{Key: "expireAfterSeconds", Value: seconds},
		}},
	}
	if err := db.RunCommand(ctx, cmd).Err(); err != nil {
		return fmt.Errorf("mongo: update TTL index on %s.%s: %w", coll, field, err)
	}
	return nil
}

// PutChallenge records the challenge issued to ep, replacing any previous one.
func (s *Store) PutChallenge(ctx context.Context, ep valve.Endpoint, challenge int32) error {
	doc := challengeDoc{ID: key(ep), Value: challenge, UpdatedAt: time.Now()}
	_, err := s.challenges.ReplaceOne(ctx, bson.D{{Key: "_id", Value: doc.ID}}, doc, options.Replace().SetUpsert(true))
	if err != nil {
		return fmt.Errorf("mongo: put challenge for %v: %w", ep, err)
	}
	return nil
}

// TakeChallenge returns and removes the pending, non-expired challenge of ep.
func (s *Store) TakeChallenge(ctx context.Context, ep valve.Endpoint) (int32, bool, error) {
	var doc challengeDoc
	err := s.challenges.FindOneAndDelete(ctx, bson.D{{Key: "_id", Value: key(ep)}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("mongo: take challenge for %v: %w", ep, err)
	}
	if time.Since(doc.UpdatedAt) >= s.opts.ChallengeExpiration {
		return 0, false, nil
	}
	return doc.Value, true, nil
}

// UpsertServer registers ep or refreshes its info and heartbeat time.
func (s *Store) UpsertServer(ctx context.Context, ep valve.Endpoint, info valve.ServerInfo) (bool, error) {
	now := time.Now()
	doc := serverDoc{ID: key(ep), Endpoint: ep.String(), Info: toInfoDoc(info), LastHeartbeat: now}
	opts := options.FindOneAndReplace().SetUpsert(true).SetReturnDocument(options.Before)
	var old serverDoc
	err := s.servers.FindOneAndReplace(ctx, bson.D{{Key: "_id", Value: doc.ID}}, doc, opts).Decode(&old)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("mongo: upsert server %v: %w", ep, err)
	}
	return now.Sub(old.LastHeartbeat) >= s.opts.HeartbeatExpiration, nil
}

// DeleteServer removes ep and reports whether it was registered and not expired.
func (s *Store) DeleteServer(ctx context.Context, ep valve.Endpoint) (bool, error) {
	var old serverDoc
	err := s.servers.FindOneAndDelete(ctx, bson.D{{Key: "_id", Value: key(ep)}}).Decode(&old)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("mongo: delete server %v: %w", ep, err)
	}
	return time.Since(old.LastHeartbeat) < s.opts.HeartbeatExpiration, nil
}

// ListServers returns up to limit non-expired servers after the given
// endpoint in ascending key order, keeping those accepted by match.
func (s *Store) ListServers(ctx context.Context, after valve.Endpoint, limit int, match func(store.Server) bool) (out []store.Server, err error) {
	if limit <= 0 {
		return nil, nil
	}
	cutoff := time.Now().Add(-s.opts.HeartbeatExpiration)
	filter := bson.D{
		{Key: "_id", Value: bson.D{{Key: "$gt", Value: key(after)}}},
		{Key: heartbeatField, Value: bson.D{{Key: "$gt", Value: cutoff}}},
	}
	findOpts := options.Find().SetSort(bson.D{{Key: "_id", Value: 1}})
	if match == nil {
		findOpts.SetLimit(int64(limit))
	}
	cur, err := s.servers.Find(ctx, filter, findOpts)
	if err != nil {
		return nil, fmt.Errorf("mongo: list servers: %w", err)
	}
	defer func() {
		if cerr := cur.Close(ctx); cerr != nil && err == nil {
			out, err = nil, fmt.Errorf("mongo: close cursor: %w", cerr)
		}
	}()
	for len(out) < limit && cur.Next(ctx) {
		var doc serverDoc
		if err := cur.Decode(&doc); err != nil {
			return nil, fmt.Errorf("mongo: decode server: %w", err)
		}
		srv := store.Server{
			Endpoint:      valve.EndpointFromKey(uint64(doc.ID)),
			Info:          doc.Info.info(),
			LastHeartbeat: doc.LastHeartbeat,
		}
		if match == nil || match(srv) {
			out = append(out, srv)
		}
	}
	if err := cur.Err(); err != nil {
		return nil, fmt.Errorf("mongo: list servers: %w", err)
	}
	return out, nil
}

// Close disconnects from the server.
func (s *Store) Close(ctx context.Context) error {
	if err := s.client.Disconnect(ctx); err != nil {
		return fmt.Errorf("mongo: disconnect: %w", err)
	}
	return nil
}
