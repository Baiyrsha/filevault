package auth

import (
	"errors"
	"testing"
	"time"
)

const secret = "test-secret"

func TestIssueAndParseToken(t *testing.T) {
	tok, err := IssueToken(secret, "user-1", "alice", time.Hour)
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}
	id, name, err := ParseToken(secret, tok)
	if err != nil {
		t.Fatalf("ParseToken: %v", err)
	}
	if id != "user-1" || name != "alice" {
		t.Fatalf("got (%q, %q), want (user-1, alice)", id, name)
	}
}

func TestParseTokenWrongSecret(t *testing.T) {
	tok, err := IssueToken(secret, "user-1", "alice", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ParseToken("other-secret", tok); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestParseTokenExpired(t *testing.T) {
	tok, err := IssueToken(secret, "user-1", "alice", -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ParseToken(secret, tok); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestParseTokenGarbage(t *testing.T) {
	if _, _, err := ParseToken(secret, "not.a.jwt"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestEmptySecretRejected(t *testing.T) {
	if _, err := IssueToken("", "user-1", "alice", time.Hour); !errors.Is(err, ErrEmptySecret) {
		t.Fatalf("IssueToken empty secret: err = %v, want ErrEmptySecret", err)
	}
	if _, _, err := ParseToken("", "whatever"); !errors.Is(err, ErrEmptySecret) {
		t.Fatalf("ParseToken empty secret: err = %v, want ErrEmptySecret", err)
	}
}

func TestPasswordHash(t *testing.T) {
	hash, err := HashPassword("s3cret-pass")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(hash, "s3cret-pass") {
		t.Fatal("CheckPassword rejected the correct password")
	}
	if CheckPassword(hash, "wrong") {
		t.Fatal("CheckPassword accepted a wrong password")
	}
}
