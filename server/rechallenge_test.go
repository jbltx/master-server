package server

import (
	"context"
	"errors"
	"testing"

	"github.com/jbltx/master-server/store/memory"
	"github.com/jbltx/master-server/valve"
)

// putFailStore fails PutChallenge once failPut is set.
type putFailStore struct {
	*memory.Store
	failPut bool
}

func (p *putFailStore) PutChallenge(ctx context.Context, ep valve.Endpoint, c int32) error {
	if p.failPut {
		return errors.New("put failed")
	}
	return p.Store.PutChallenge(ctx, ep, c)
}

// A wrong registration, for example from a forged source address, keeps the
// pending challenge, so the real game server can still register with it.
func TestWrongRegistrationKeepsChallenge(t *testing.T) {
	for _, tc := range []struct {
		name    string
		request []byte
		size    int
	}{
		{"plain", valve.MarshalChallengeRequest(), 10},
		{"xash3d fwgs", echoRequest(0xCAFEF00D), 14},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := echoServer(t)
			ctx := context.Background()
			first, _, _, err := valve.ParseChallengeResponseEcho(s.handle(ctx, echoFrom, tc.request))
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				reply := badRegistrationReply(t, s, echoFrom)
				ch, _, _, err := valve.ParseChallengeResponseEcho(reply)
				if err != nil || len(reply) != tc.size || ch != first {
					t.Fatalf("reply %x: challenge %d, want %d in %d bytes (%v)", reply, ch, first, tc.size, err)
				}
			}
			if r := s.handle(ctx, echoFrom, registrationPacket(first)); r != nil {
				t.Fatalf("reply to a valid registration: %x", r)
			}
			if st := s.Stats(); st.Registrations != 1 || st.BadChallenges != 2 || st.Challenges != 1 {
				t.Fatalf("stats %+v", st)
			}
			// A matching registration consumes the challenge.
			reply := s.handle(ctx, echoFrom, registrationPacket(first))
			ch, _, _, err := valve.ParseChallengeResponseEcho(reply)
			if err != nil || ch == first {
				t.Fatalf("challenge %d registered twice (reply %x, %v)", first, reply, err)
			}
			if st := s.Stats(); st.Refreshes != 0 || st.BadChallenges != 3 || st.Challenges != 2 {
				t.Fatalf("stats %+v", st)
			}
		})
	}
}

func TestRegistrationWithoutPendingIssuesChallenge(t *testing.T) {
	s, _ := echoServer(t)
	reply := badRegistrationReply(t, s, echoFrom)
	if len(reply) != 10 {
		t.Fatalf("reply %x", reply)
	}
	ch, err := valve.ParseChallengeResponse(reply)
	if err != nil {
		t.Fatal(err)
	}
	if r := s.handle(context.Background(), echoFrom, registrationPacket(ch)); r != nil {
		t.Fatalf("reply to a valid registration: %x", r)
	}
	if st := s.Stats(); st.Registrations != 1 || st.BadChallenges != 1 || st.Challenges != 1 {
		t.Fatalf("stats %+v", st)
	}
}

func TestWrongRegistrationPutBackError(t *testing.T) {
	st := &putFailStore{Store: newMemStore()}
	s := New(st, WithLogger(testLogger))
	ctx := context.Background()
	if _, err := valve.ParseChallengeResponse(s.handle(ctx, echoFrom, valve.MarshalChallengeRequest())); err != nil {
		t.Fatal(err)
	}
	st.failPut = true
	if r := s.handle(ctx, echoFrom, registrationPacket(-5)); r != nil {
		t.Fatalf("reply after a store error: %x", r)
	}
	if got := s.Stats(); got.StoreErrors != 1 || got.BadChallenges != 1 || got.Challenges != 1 {
		t.Fatalf("stats %+v", got)
	}
}
