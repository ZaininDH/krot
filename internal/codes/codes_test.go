package codes

import (
	"strings"
	"testing"
)

func TestCodeFormat(t *testing.T) {
	c := Code()
	if !Valid(c) {
		t.Fatalf("generated code %q is not valid", c)
	}
	if len(c) != 7 {
		t.Fatalf("length %d", len(c))
	}
	if Valid("KR-ABCI") {
		t.Fatal("I is not in the alphabet")
	}
	if Valid("KR-7F3K") {
		t.Fatal("digits are not in the alphabet")
	}
	if Valid("KR-ABCD") == false {
		t.Fatal("valid code rejected")
	}
	if Valid("KR-ABCDE") {
		t.Fatal("5 chars accepted")
	}
	if Valid("AB-ABCD") {
		t.Fatal("prefix not checked")
	}
}

func TestCodeNear(t *testing.T) {
	near := CodeNear("KR-ABCD")
	if len(near) != 4*(len(Alphabet)-1) {
		t.Fatalf("one-symbol variants: %d", len(near))
	}
	for _, n := range near {
		if n == "KR-ABCD" {
			t.Fatal("original listed as near")
		}
		if !Valid(n) {
			t.Fatalf("near code %q invalid", n)
		}
	}
}

func TestReserveRejectsNearMiss(t *testing.T) {
	r := NewReserve([]string{"KR-ABCD"})
	if !r.Has("KR-ABCD") {
		t.Fatal("taken code not found")
	}
	if n, ok := r.Near("KR-ABCE"); !ok || n != "KR-ABCD" {
		t.Fatalf("near miss not detected: %s %v", n, ok)
	}
	if _, ok := r.Near("KR-XYWZ"); ok {
		t.Fatal("2+ symbols apart reported as near")
	}
}

func TestGenerateFillsExhaustedAlphabet(t *testing.T) {
	r := NewReserve(nil)
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		c := Generate(r)
		if seen[c] {
			t.Fatalf("duplicate code %q at step %d", c, i)
		}
		if r.Count() != i+1 {
			t.Fatalf("reserve size %d", r.Count())
		}
		seen[c] = true
	}
}

func TestCredentialFormat(t *testing.T) {
	id, secret := KeyID(), KeySecret()
	if len(id) != 8 || len(secret) != 48 {
		t.Fatalf("id %d secret %d", len(id), len(secret))
	}
	line := Format(id, secret)
	if !strings.HasPrefix(line, "krt1_") {
		t.Fatalf("format %q", line)
	}
	if line != "krt1_"+id+"_"+secret {
		t.Fatalf("format %q", line)
	}
}
