package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// どのリクエスト body も数百バイトで収まる（最大は reset の号機リスト）。
// 上限が無いと、巨大な body を送るだけでメモリを使わせられる。
const maxRequestBodyBytes = 64 << 10

func LimitBody(n int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, n)
			next.ServeHTTP(w, r)
		})
	}
}

var (
	errInvalidJSON  = errors.New("invalid JSON body")
	errBodyTooLarge = errors.New("request body too large")
)

func readBody(r *http.Request) ([]byte, error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, errBodyTooLarge
		}
		return nil, errInvalidJSON
	}
	return raw, nil
}

// body を dst に読み込む。required に挙げたキーが無ければエラーにする。
//
// 生成型は必須の整数を非ポインタで持つので、そのまま Decode すると欠落と 0 を区別
// できない。0 階を含む建物では、destinationFloor の付け忘れが黙って 0 階行きになる。
func decodeBody(r *http.Request, dst any, required ...string) error {
	raw, err := readBody(r)
	if err != nil {
		return err
	}
	return decodeJSON(raw, dst, required...)
}

func decodeJSON(raw []byte, dst any, required ...string) error {
	if err := json.Unmarshal(raw, dst); err != nil {
		return errInvalidJSON
	}
	if len(required) == 0 {
		return nil
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return errInvalidJSON
	}
	for _, k := range required {
		if v, ok := keys[k]; !ok || bytes.Equal(v, []byte("null")) {
			return fmt.Errorf("missing required field %q", k)
		}
	}
	return nil
}
