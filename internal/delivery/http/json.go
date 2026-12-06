package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"unicode/utf8"
)

// errInvalidJSONEncoding означает, что тело запроса не является валидным UTF-8:
// encoding/json молча заменяет битые байты на U+FFFD, поэтому сырые байты
// проверяются до декодирования и такое тело отклоняется с 400.
var errInvalidJSONEncoding = errors.New("request body is not valid utf-8")

// decodeJSON читает JSON-тело запроса с лимитом размера, запретом неизвестных полей
// и строгой проверкой UTF-8. Превышение лимита возвращает *http.MaxBytesError.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	if err != nil {
		return err
	}
	if !utf8.Valid(raw) {
		return errInvalidJSONEncoding
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}
