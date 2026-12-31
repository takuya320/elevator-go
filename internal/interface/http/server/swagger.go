package server

import (
	"encoding/json"
	"fmt"
	"net/http"

	"elevator-go/internal/interface/http/oapi"
)

// Swagger UI は CDN から読むが、バージョンを固定し SRI（integrity）を付ける。
// "@5" のような範囲指定だと、CDN 側の差し替えや新リリースがそのまま /docs で実行される。
// 更新するときは版数と 2 つのハッシュを一緒に変える:
//
//	curl -sL https://unpkg.com/swagger-ui-dist@<version>/<file> | openssl dgst -sha384 -binary | openssl base64 -A
const swaggerUIHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <title>Elevator Simulator API</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5.36.0/swagger-ui.css"
        integrity="sha384-z/AtSaOHGn5MJ5auAHXUypohywlIWLBZo1jeGmhdpVIbCnFhxAH92cwdV41oyINc" crossorigin="anonymous">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5.36.0/swagger-ui-bundle.js"
          integrity="sha384-fUpRgC19yPykTqzdrUbdAg8NTiu16NEKf9U12J+IJWCg8/1mEI8f2+PEIz60Wyd+" crossorigin="anonymous"></script>
  <script>
    window.addEventListener('load', () => {
      window.ui = SwaggerUIBundle({
        url: '/openapi.json',
        dom_id: '#swagger-ui',
        deepLinking: true,
      });
    });
  </script>
</body>
</html>
`

// 生成済みの埋め込み spec を流用する。docs/openapi.yaml を別途複製しないので一次ソースは一つに保たれる。
func SpecHandler() (http.HandlerFunc, error) {
	swagger, err := oapi.GetSwagger()
	if err != nil {
		return nil, fmt.Errorf("load embedded openapi spec: %w", err)
	}
	body, err := json.Marshal(swagger)
	if err != nil {
		return nil, fmt.Errorf("marshal openapi spec: %w", err)
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}, nil
}

func SwaggerUIHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(swaggerUIHTML))
	}
}
