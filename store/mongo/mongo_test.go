//go:build !nomongo

package mongo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/jbltx/master-server/store"
	"github.com/jbltx/master-server/store/storetest"
)

const urlEnv = "MASTERSERVER_TEST_MONGO_URL"

func TestConformance(t *testing.T) {
	url := os.Getenv(urlEnv)
	if url == "" {
		t.Skip(urlEnv + " is not set")
	}
	storetest.Run(t, func(t *testing.T, opts store.Options) store.Store {
		opts.URL = url
		opts.Name = randomName()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s, err := store.Open(ctx, "mongo", opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { dropDatabase(t, url, opts.Name) })
		return s
	})
}

func dropDatabase(t *testing.T, url, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := mongo.Connect(options.Client().ApplyURI(url))
	if err != nil {
		t.Errorf("drop %s: %v", name, err)
		return
	}
	defer func() { _ = c.Disconnect(ctx) }()
	if err := c.Database(name).Drop(ctx); err != nil {
		t.Errorf("drop %s: %v", name, err)
	}
}

func randomName() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "masterserver_test_" + hex.EncodeToString(b)
}

func TestTTLUpdate(t *testing.T) {
	url := os.Getenv(urlEnv)
	if url == "" {
		t.Skip(urlEnv + " is not set")
	}
	name := randomName()
	t.Cleanup(func() { dropDatabase(t, url, name) })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	openClose := func(hb, ch time.Duration) {
		t.Helper()
		s, err := store.Open(ctx, "mongo", store.Options{HeartbeatExpiration: hb, ChallengeExpiration: ch, URL: url, Name: name})
		if err != nil {
			t.Fatalf("open(%v, %v): %v", hb, ch, err)
		}
		if err := s.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
	openClose(600*time.Second, 30*time.Second)
	openClose(900*time.Second, 45*time.Second)
	openClose(900*time.Second, 45*time.Second)

	c, err := mongo.Connect(options.Client().ApplyURI(url))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Disconnect(ctx) }()
	db := c.Database(name)
	for _, tc := range []struct {
		coll, field string
		want        int64
	}{
		{serversCollection, heartbeatField, 900},
		{challengesCollection, updatedAtField, 45},
	} {
		cur, err := db.Collection(tc.coll).Indexes().List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var idx []bson.M
		if err := cur.All(ctx, &idx); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, ix := range idx {
			if ix["name"] != tc.field+"_1" {
				continue
			}
			found = true
			var got int64
			switch v := ix["expireAfterSeconds"].(type) {
			case int32:
				got = int64(v)
			case int64:
				got = v
			case float64:
				got = int64(v)
			default:
				t.Fatalf("%s: expireAfterSeconds has type %T", tc.coll, v)
			}
			if got != tc.want {
				t.Errorf("%s.%s expireAfterSeconds = %d, want %d", tc.coll, tc.field, got, tc.want)
			}
		}
		if !found {
			t.Errorf("%s: no index %s_1 in %v", tc.coll, tc.field, idx)
		}
	}
}
