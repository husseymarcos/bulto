package sharelinks

import (
	"errors"
	"strings"
	"testing"
)

var errTaken = errors.New("unique token")

// fakeTokens is a token source that hands out tokens in order, then
// repeats the last one forever.
func fakeTokens(tokens ...string) func() (string, error) {
	calls := 0
	return func() (string, error) {
		token := tokens[len(tokens)-1]
		if calls < len(tokens) {
			token = tokens[calls]
		}
		calls++
		return token, nil
	}
}

func TestInsertWithTokenRetriesOnCollision(t *testing.T) {
	existing := strings.Repeat("a", 64)
	fresh := strings.Repeat("b", 64)
	create := func(token string) error {
		if token == existing {
			return errTaken
		}
		return nil
	}
	exists := func(token string) (bool, error) { return token == existing, nil }

	token, err := insertWithToken(fakeTokens(existing, existing, fresh), create, exists)
	if err != nil {
		t.Fatal(err)
	}
	if token != fresh {
		t.Fatalf("token = %q, want the fresh token after two collisions", token)
	}
}

func TestInsertWithTokenGivesUpAfterCollisions(t *testing.T) {
	existing := strings.Repeat("a", 64)
	attempts := 0
	create := func(token string) error {
		attempts++
		return errTaken
	}
	exists := func(token string) (bool, error) { return true, nil }

	_, err := insertWithToken(fakeTokens(existing), create, exists)
	if !errors.Is(err, ErrTokenCollision) {
		t.Fatalf("err = %v, want ErrTokenCollision", err)
	}
	if attempts != 5 {
		t.Fatalf("attempts = %d, want 5", attempts)
	}
}

func TestInsertWithTokenReturnsOtherFailuresAtOnce(t *testing.T) {
	existing := strings.Repeat("a", 64)
	boom := errors.New("boom")
	attempts := 0
	create := func(token string) error {
		attempts++
		return boom
	}
	exists := func(token string) (bool, error) { return token == strings.Repeat("z", 64), nil }

	_, err := insertWithToken(fakeTokens(existing), create, exists)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the create failure", err)
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1 (no retry when the token is free)", attempts)
	}
}

func TestInsertWithTokenReturnsGeneratorFailure(t *testing.T) {
	boom := errors.New("no entropy")
	generate := func() (string, error) { return "", boom }
	create := func(token string) error { return nil }
	exists := func(token string) (bool, error) { return false, nil }

	_, err := insertWithToken(generate, create, exists)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the generator failure", err)
	}
}
