package main

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

func TestTokenIsVerifiableWithJWKS(t *testing.T) {
	h, err := newHandler("http://issuer.test", "nakamise")
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) []byte {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.Bytes()
	}
	var keys jose.JSONWebKeySet
	if err := json.Unmarshal(get("/jwks"), &keys); err != nil {
		t.Fatal(err)
	}
	tok, err := jwt.ParseSigned(string(get("/token?sub=s1&kind=seller&shop=a&shop=b")), []jose.SignatureAlgorithm{jose.ES256})
	if err != nil {
		t.Fatal(err)
	}
	var claims struct {
		Iss   string   `json:"iss"`
		Aud   string   `json:"aud"`
		Sub   string   `json:"sub"`
		Kind  string   `json:"nakamise_kind"`
		Shops []string `json:"nakamise_shop_ids"`
	}
	if err := tok.Claims(keys, &claims); err != nil {
		t.Fatal(err)
	}
	if claims.Iss != "http://issuer.test" || claims.Aud != "nakamise" || claims.Sub != "s1" || claims.Kind != "seller" || !slices.Equal(claims.Shops, []string{"a", "b"}) {
		t.Fatalf("got %+v", claims)
	}
}
