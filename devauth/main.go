// devauth は、手元で試すためのトークンを発行する。本番では使わない。
//
// 署名の鍵は起動のたびに作り、保存しない。誰にでも発行するので、外部に公開しない。
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

func main() {
	h, err := newHandler(os.Getenv("ISSUER"), os.Getenv("AUDIENCE"))
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: ":8080", Handler: h, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

func newHandler(issuer, audience string) (http.Handler, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	kid := rand.Text()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: key, KeyID: kid}}, nil)
	if err != nil {
		return nil, err
	}
	keys, err := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: key.Public(), KeyID: kid, Algorithm: "ES256", Use: "sig"}}})
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(keys)
	})
	// 例: /token?sub=seller-1&kind=seller&shop=shop-a
	mux.HandleFunc("GET /token", func(w http.ResponseWriter, r *http.Request) {
		q, now := r.URL.Query(), time.Now()
		token, err := jwt.Signed(signer).Claims(map[string]any{
			"iss": issuer, "aud": audience, "sub": q.Get("sub"),
			"iat": now.Unix(), "exp": now.Add(12 * time.Hour).Unix(),
			"nakamise_kind": q.Get("kind"), "nakamise_shop_ids": q["shop"], "nakamise_roles": q["role"],
		}).Serialize()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(token))
	})
	return mux, nil
}
