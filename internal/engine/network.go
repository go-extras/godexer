package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/host"
)

// The operations of the extension godexer/http (network.md). The machine
// performs the transfer; the engine judges the status and the size of the
// answer.

// request is http.get, http.post, http.put, http.patch or http.delete
// (network.md, section 5).
func request(method string) func(context.Context, *call) error {
	return func(ctx context.Context, c *call) error {
		r := host.Request{
			Transfer: transfer(c, "url"), Operation: "http." + strings.ToLower(method), Method: method,
			MaxBody: arg[int64](c, "maxBody"),
		}
		if method == "GET" || arg[bool](c, "readOnly") {
			c.changed = new(false)
		}
		if _, ok := c.args["body"]; ok {
			in, err := c.stream(ctx, "body")
			if err != nil {
				c.outcome, c.changed = notStarted, new(false)
				return err
			}
			defer in.close()
			switch {
			case in.file != "":
				r.BodyFile = in.file
			case in.reader != nil:
				r.BodySource = in.reader
			default:
				r.Body = &in.text
			}
		}
		resp, err := host.NetworkOf(c.host).Request(ctx, r)
		if _, failed := errors.AsType[*sourceError](err); failed {
			// The request got a part of its body, and was ended (network.md,
			// section 10.4).
			c.outcome = unknown
			return err
		}
		return c.answered(resp, err, r.MaxBody)
	}
}

// checkService is http.check (network.md, section 6).
func checkService(ctx context.Context, c *call) error {
	c.changed = new(false)
	r := host.Request{Transfer: transfer(c, "url"), Operation: "http.check", Method: "GET", MaxBody: -1}
	resp, err := host.NetworkOf(c.host).Request(ctx, r)
	return c.answered(resp, err, -1)
}

// upload is http.upload (network.md, section 8).
func upload(ctx context.Context, c *call) error {
	r := host.Request{
		Transfer: transfer(c, "to"), Operation: "http.upload", Method: arg[string](c, "method"),
		Upload: arg[string](c, "path"), MaxBody: -1,
	}
	resp, err := host.NetworkOf(c.host).Request(ctx, r)
	if err == nil {
		c.fields = map[string]any{"statusCode": nil} // a scheme without a status
	}
	return c.answered(resp, err, -1)
}

// download is http.download (network.md, section 7). No failure leaves a
// changed file, so only a lost session leaves the outcome unknown.
func download(ctx context.Context, c *call) error {
	d := host.Download{Transfer: transfer(c, "url"), To: arg[string](c, "to"), SHA256: strings.ToLower(arg[string](c, "sha256"))}
	if v, ok := c.args["permissions"].(int64); ok {
		d.Permissions = new(int(v))
	}
	if c.dry { // it compares, and fetches nothing (network.md, section 9.3)
		changed, err := host.NetworkOf(c.host).Plan(ctx, d)
		c.changed, c.changedUnknown = changed, err == nil && changed == nil
		return err
	}
	changed, err := host.NetworkOf(c.host).Download(ctx, d)
	c.changed = &changed
	if known, ok := errors.AsType[*host.Error](err); ok && notSent(known.Code) {
		c.outcome = notStarted
	}
	return err
}

// transfer reads the arguments that every network operation has. at is the
// name of the URL.
func transfer(c *call, at string) host.Transfer {
	t := host.Transfer{
		URL: arg[string](c, at), User: arg[string](c, "user"), CA: arg[string](c, "ca"),
		ConnectTimeout: arg[time.Duration](c, "connectTimeout"), Redirects: int(arg[int64](c, "redirects")),
		Private: c.mask.Field(at) != nil, Headers: make(map[string]string),
	}
	if password, ok := c.args["password"].(string); ok {
		t.Password = &password
	}
	for name, v := range arg[map[string]any](c, "headers") {
		t.Headers[name], _ = v.(string)
	}
	return t
}

// answered completes the result of a request. maxBody is -1 if the result
// holds no body.
func (c *call) answered(resp host.Response, err error, maxBody int64) error {
	known, _ := errors.AsType[*host.Error](err)
	switch {
	case err == nil && maxBody >= 0 && int64(len(resp.Body)) > maxBody:
		err = &host.Error{Code: diag.DataTooLarge, Msg: fmt.Sprintf("the answer has more than %d bytes", maxBody)}
		resp.Body = ""
	case known != nil && (notSent(known.Code) || known.Code == diag.PermissionDenied):
		c.outcome, c.changed = notStarted, new(false)
		return err
	case known != nil && known.Code == diag.TransferInterrupted:
		c.outcome = unknown
		return err
	case err != nil && (known == nil || known.Code != diag.DataTooLarge):
		return err
	}
	if c.fields == nil {
		c.fields = make(map[string]any)
	}
	if resp.Status != nil {
		c.fields["statusCode"] = int64(*resp.Status)
	}
	if maxBody >= 0 {
		headers := make(map[string]any, len(resp.Headers))
		for name, v := range resp.Headers {
			headers[name] = v
		}
		c.fields["headers"] = headers
		if err == nil {
			c.fields["body"] = resp.Body
		}
	}
	if err != nil || resp.Status == nil {
		return err
	}
	if !accepted(c, *resp.Status) {
		return &host.Error{Code: diag.UnacceptedStatus, Msg: fmt.Sprintf("the server answered with the status %d", *resp.Status)}
	}
	return nil
}

// accepted reports whether a status is a success: the one of "expect", or
// every status from 200 to 299 without it.
func accepted(c *call, status int) bool {
	if want, ok := c.args["expect"].(int64); ok {
		return int64(status) == want
	}
	return status >= 200 && status <= 299
}

// notSent reports whether a failure of a network operation happened before
// anything was sent.
func notSent(code string) bool {
	switch code {
	case diag.ServerUnreachable, diag.ServerNotTrusted, diag.StartFailed, diag.InvalidArgument,
		diag.FileNotFound, diag.WrongFileKind:
		return true
	}
	return false
}
