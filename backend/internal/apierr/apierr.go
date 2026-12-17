// Package apierr answers errors in the API's contract shape, as auth.error does: {"detail": {"code": "<code>", ...}}
// with the values the page reads (login_url, retry_after) beside the code. A request FastAPI would not route is
// {"detail": "Not Found"}, a request whose body fails validation a 422 with the list of what was wrong.
package apierr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// Error is an error answer. Returned from a Huma handler it is written as it is (huma.StatusError), with Headers
// (huma.HeadersError).
type Error struct {
	Status  int         `json:"-"`
	Detail  any         `json:"detail"`
	Headers http.Header `json:"-"`
}

func (e *Error) Error() string {
	if text, ok := e.Detail.(string); ok {
		return text
	}
	if params, ok := e.Detail.(map[string]any); ok {
		if code, ok := params["code"].(string); ok {
			return code
		}
	}
	// A validation failure: the list of what was wrong
	return http.StatusText(e.Status)
}

func (e *Error) GetStatus() int          { return e.Status }
func (e *Error) GetHeaders() http.Header { return e.Headers }

// New is the error `code` with HTTP status `status`: {"detail": {"code": code, ...params}}. A param may be nil: it is
// sent as null (login_url without a hub).
func New(status int, code string, params map[string]any) error {
	detail := map[string]any{"code": code}
	for k, v := range params {
		detail[k] = v
	}
	return &Error{Status: status, Detail: detail}
}

// Plain is FastAPI's own answer to what no route takes: {"detail": "<reason>"} (404 Not Found, 405 Method Not Allowed).
func Plain(status int) *Error {
	return &Error{Status: status, Detail: http.StatusText(status)}
}

// Failed is a fault of the database, or the end of the request if that is what stopped the query, whatever the driver
// calls it.
func Failed(ctx context.Context, doing string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("%s: %w", doing, err)
}

// Write answers err where no handler returns it (a middleware): an *Error as it is, anything else as Huma's 500,
// logged with its text (newError), which the answer doesn't have.
func Write(api huma.API, ctx huma.Context, err error) {
	var e *Error
	if !errors.As(err, &e) {
		_ = huma.WriteErr(api, ctx, http.StatusInternalServerError, "unexpected error occurred", err)
		return
	}
	for name, values := range e.Headers {
		for _, v := range values {
			ctx.AppendHeader(name, v)
		}
	}
	ctx.SetHeader("Content-Type", "application/json")
	ctx.SetStatus(e.Status)
	_ = api.Marshal(ctx.BodyWriter(), "application/json", e)
}

// How Huma words a missing property (validation.MsgExpectedRequiredProperty)
const (
	missingPrefix = "expected required property "
	missingSuffix = " to be present"
)

// ValidationItem is one entry of a 422's detail list: FastAPI's shape, but never with the value that was sent.
type ValidationItem struct {
	Type string `json:"type"`
	Loc  []any  `json:"loc"`
	Msg  string `json:"msg"`
}

// serverFault is what Starlette answers when a handler fails: the plain text "Internal Server Error", whatever went wrong.
type serverFault struct{}

func (serverFault) Error() string             { return http.StatusText(http.StatusInternalServerError) }
func (serverFault) GetStatus() int            { return http.StatusInternalServerError }
func (serverFault) ContentType(string) string { return PlainType }

// PlainType is the content type of a 500's answer.
const PlainType = "text/plain; charset=utf-8"

// PlainFormat is how a 500's answer is written (Config.Formats[PlainFormatName]).
var PlainFormat = huma.Format{Marshal: func(w io.Writer, v any) error {
	_, err := io.WriteString(w, http.StatusText(http.StatusInternalServerError))
	return err
}}

// PlainFormatName is the name Huma looks the format up by (the type without its parameters).
const PlainFormatName = "text/plain"

func init() {
	// Huma's own failures (validation, an unreadable body, ...) answer in the contract's shape
	huma.NewError = newError
	// Arrays are never null in the document
	huma.DefaultArrayNullable = false
}

func newError(status int, msg string, errs ...error) huma.StatusError {
	if status >= http.StatusInternalServerError {
		// What a handler returned that isn't an answer of its own: the text of the errors only, never the request
		attrs := []any{"status", status}
		hungUp := false
		for _, err := range errs {
			if err != nil {
				attrs = append(attrs, "error", err.Error())
				hungUp = hungUp || errors.Is(err, context.Canceled)
			}
		}
		// A client that went away mid-request (a page left while loading) is no fault of the app; nobody reads the 500
		if hungUp {
			slog.Debug(msg, attrs...)
		} else {
			slog.Error(msg, attrs...)
		}
	}
	if status == http.StatusInternalServerError {
		return serverFault{}
	}
	// Huma answers a body that isn't JSON, or is missing, with 400; here that is a 422, too
	switch {
	case status == http.StatusBadRequest && msg == "validation failed":
		return &Error{Status: http.StatusUnprocessableEntity, Detail: []ValidationItem{
			{Type: "json_invalid", Loc: []any{"body"}, Msg: "JSON decode error"},
		}}
	case status == http.StatusBadRequest && msg == "request body is required":
		return &Error{Status: http.StatusUnprocessableEntity, Detail: []ValidationItem{
			{Type: "missing", Loc: []any{"body"}, Msg: "Field required"},
		}}
	case status != http.StatusUnprocessableEntity:
		return &Error{Status: status, Detail: msg}
	}
	items := make([]ValidationItem, 0, len(errs))
	for _, err := range errs {
		if err == nil {
			continue
		}
		item := ValidationItem{Type: "invalid", Loc: []any{"body"}, Msg: err.Error()}
		var detailer huma.ErrorDetailer
		if errors.As(err, &detailer) {
			d := detailer.ErrorDetail()
			item.Msg, item.Loc = d.Message, location(d.Location)
		}
		if strings.HasPrefix(item.Msg, missingPrefix) && strings.HasSuffix(item.Msg, missingSuffix) {
			// Huma reports the object, and names the property in the text; a 422's loc names the property
			name := strings.TrimSuffix(strings.TrimPrefix(item.Msg, missingPrefix), missingSuffix)
			item.Type, item.Loc, item.Msg = "missing", append(item.Loc, name), "Field required"
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		items = append(items, ValidationItem{Type: "invalid", Loc: []any{"body"}, Msg: msg})
	}
	return &Error{Status: status, Detail: items}
}

// location turns Huma's "body.items[2].title" into a 422's loc, ["body", "items", 2, "title"].
func location(path string) []any {
	loc := []any{}
	for _, part := range strings.Split(path, ".") {
		name, rest, _ := strings.Cut(part, "[")
		if name != "" {
			loc = append(loc, name)
		}
		for rest != "" {
			index, more, _ := strings.Cut(rest, "]")
			if n, err := strconv.Atoi(index); err == nil {
				loc = append(loc, n)
			} else {
				loc = append(loc, index)
			}
			_, rest, _ = strings.Cut(more, "[")
		}
	}
	if len(loc) == 0 {
		loc = append(loc, "body")
	}
	return loc
}
