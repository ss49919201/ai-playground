package access

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"
)

// ErrUnknownKey は kid に対応する公開鍵が見つからないときに返る。
var ErrUnknownKey = errors.New("access: 不明な kid")

// RemoteKeys は Cloudflare Access の証明書エンドポイント
// (https://<team>.cloudflareaccess.com/cdn-cgi/access/certs) から公開鍵を取得してキャッシュする。
// Access は鍵を定期的にローテーションするため、未知の kid が来たら取り直す。
type RemoteKeys struct {
	URL    string
	Client *http.Client
	// TTL を過ぎたら鍵を取り直す。0 のときは 1 時間。
	TTL time.Duration
	Now func() time.Time

	mu        sync.Mutex
	keys      map[string]*rsa.PublicKey
	fetchedAt time.Time
}

// 未知の kid による取り直しの最短間隔。不正な kid で証明書エンドポイントを叩かせないため。
const minRefetchInterval = time.Minute

func (r *RemoteKeys) Key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	ttl := r.TTL
	if ttl == 0 {
		ttl = time.Hour
	}

	stale := r.keys == nil || now().Sub(r.fetchedAt) > ttl
	if k, ok := r.keys[kid]; ok && !stale {
		return k, nil
	}
	if stale || now().Sub(r.fetchedAt) > minRefetchInterval {
		if err := r.fetch(ctx, now()); err != nil {
			return nil, err
		}
	}
	if k, ok := r.keys[kid]; ok {
		return k, nil
	}
	return nil, ErrUnknownKey
}

type jwks struct {
	Keys []struct {
		Kid string `json:"kid"`
		Kty string `json:"kty"`
		N   string `json:"n"`
		E   string `json:"e"`
	} `json:"keys"`
}

func (r *RemoteKeys) fetch(ctx context.Context, now time.Time) error {
	client := r.Client
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("access: 証明書の取得に失敗: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("access: 証明書の取得に失敗: status %d", res.StatusCode)
	}

	var set jwks
	if err := json.NewDecoder(res.Body).Decode(&set); err != nil {
		return fmt.Errorf("access: 証明書の解析に失敗: %w", err)
	}
	keys := make(map[string]*rsa.PublicKey, len(set.Keys))
	for _, k := range set.Keys {
		if k.Kty != "RSA" {
			continue
		}
		pub, err := rsaKey(k.N, k.E)
		if err != nil {
			continue
		}
		keys[k.Kid] = pub
	}
	r.keys = keys
	r.fetchedAt = now
	return nil
}

func rsaKey(n, e string) (*rsa.PublicKey, error) {
	nb, err := base64.RawURLEncoding.DecodeString(n)
	if err != nil {
		return nil, err
	}
	eb, err := base64.RawURLEncoding.DecodeString(e)
	if err != nil {
		return nil, err
	}
	ei := new(big.Int).SetBytes(eb)
	if !ei.IsInt64() || ei.Int64() > 1<<31-1 {
		return nil, errors.New("access: e が大きすぎる")
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: int(ei.Int64())}, nil
}
