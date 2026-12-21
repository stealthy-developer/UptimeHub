package security

import "testing"

func TestHashToken(t *testing.T) {
	// Must match PostgreSQL: 'sha256:' || encode(sha256(convert_to('abc123','UTF8')),'hex'),
	// which the startup migration uses for tokens stored before hashing.
	const want = "sha256:6ca13d52ca70c883e0f0bb101e425a89e8624de51db2d2392593af6a84118090"
	if got := HashToken("abc123"); got != want {
		t.Fatalf("HashToken = %q, want %q", got, want)
	}
	if !IsHashed(want) {
		t.Fatal("IsHashed should be true for a digest")
	}
	if IsHashed("abc123") {
		t.Fatal("IsHashed should be false for a plaintext token")
	}
	if !TokenMatches("abc123", want) {
		t.Fatal("TokenMatches should accept the right token")
	}
	if TokenMatches("abc124", want) {
		t.Fatal("TokenMatches should reject a wrong token")
	}
}
