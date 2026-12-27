package browserrules

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

const (
	corsSafelistValueLengthLimit = 128
	corsSafelistValueSizeLimit   = 1024
)

// NeedsCORSPreflight reports whether a request method or header needs a preflight.
func NeedsCORSPreflight(req *http.Request) bool {
	if req == nil {
		return false
	}
	return !isSimpleCORSMethod(req.Method) || len(FindCORSPreflightHeaders(req.Header)) > 0
}

// FindCORSPreflightHeaders returns sorted lower-case header names outside
// the CORS safelist. Browser-controlled headers are excluded.
func FindCORSPreflightHeaders(headers http.Header) []string {
	names := make(map[string]struct{})
	var safelisted []string
	safelistValueSize := 0
	for name, values := range headers {
		lower := strings.ToLower(strings.TrimSpace(name))
		if lower == "" || isBrowserControlledCORSHeader(lower) {
			continue
		}
		for _, value := range values {
			value = strings.Trim(value, " \t\r\n")
			if !isCORSSafelistedRequestHeader(lower, value) {
				names[lower] = struct{}{}
				continue
			}
			safelisted = append(safelisted, lower)
			safelistValueSize += len(value)
		}
	}
	if safelistValueSize > corsSafelistValueSizeLimit {
		for _, name := range safelisted {
			names[name] = struct{}{}
		}
	}
	out := make([]string, 0, len(names))
	for name := range names {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// CheckCORSPreflight returns a browser-facing blocking reason, or
// an empty string when the preflight permits the method and request headers.
func CheckCORSPreflight(resp *http.Response, method string, requestHeaders []string, ctx Context) string {
	if resp == nil {
		return "preflight returned no response"
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Sprintf("preflight returned HTTP %d; browsers require a successful 2xx preflight response", resp.StatusCode)
	}
	if msg := CheckCORSOrigin(resp.Header, ctx); msg != "" {
		return "preflight " + msg
	}
	if !isSimpleCORSMethod(method) && !corsHeaderAllowsToken(resp.Header.Get("Access-Control-Allow-Methods"), method, !ctx.WithCredentials) {
		return fmt.Sprintf("preflight Access-Control-Allow-Methods does not allow %s", strings.ToUpper(method))
	}
	if len(requestHeaders) > 0 {
		allowedHeaders := resp.Header.Get("Access-Control-Allow-Headers")
		for _, header := range requestHeaders {
			if !corsHeaderAllowsToken(allowedHeaders, header, !ctx.WithCredentials) {
				return fmt.Sprintf("preflight Access-Control-Allow-Headers does not allow %s", header)
			}
		}
	}
	return ""
}

// CheckCORSResponse returns a blocking reason when the actual response
// does not satisfy the origin and credential rules.
func CheckCORSResponse(resp *http.Response, ctx Context) string {
	if resp == nil {
		return fmt.Sprintf("response is missing Access-Control-Allow-Origin for origin %s", ctx.Origin)
	}
	return CheckCORSOrigin(resp.Header, ctx)
}

// CheckCORSOrigin checks Access-Control-Allow-Origin and, for credentialed
// requests, Access-Control-Allow-Credentials.
func CheckCORSOrigin(headers http.Header, ctx Context) string {
	if values := headers.Values("Access-Control-Allow-Origin"); len(values) > 1 {
		return fmt.Sprintf("response contains %d Access-Control-Allow-Origin headers; browsers require exactly one", len(values))
	}
	allowOrigin := strings.TrimSpace(headers.Get("Access-Control-Allow-Origin"))
	if allowOrigin == "" {
		return fmt.Sprintf("response is missing Access-Control-Allow-Origin for origin %s", ctx.Origin)
	}
	if ctx.WithCredentials && allowOrigin == "*" {
		return fmt.Sprintf("response uses Access-Control-Allow-Origin: * but credentials require the exact origin %s", ctx.Origin)
	}
	if allowOrigin != "*" && allowOrigin != ctx.Origin {
		return fmt.Sprintf("response allows origin %s, not %s", allowOrigin, ctx.Origin)
	}
	if ctx.WithCredentials && !strings.EqualFold(strings.TrimSpace(headers.Get("Access-Control-Allow-Credentials")), "true") {
		return "response is missing Access-Control-Allow-Credentials: true for a credentialed request"
	}
	return ""
}

// FindHiddenResponseHeaders returns sorted response header names that page
// script cannot read. Set-Cookie and Set-Cookie2 always remain hidden.
func FindHiddenResponseHeaders(headers http.Header, ctx Context) []string {
	if !ctx.EnforceCORS {
		return nil
	}
	exposed := make(map[string]struct{})
	exposeAll := false
	for _, value := range headers.Values("Access-Control-Expose-Headers") {
		for part := range strings.SplitSeq(value, ",") {
			name := strings.ToLower(strings.TrimSpace(part))
			if name == "" {
				continue
			}
			if name == "*" && !ctx.WithCredentials {
				exposeAll = true
			}
			exposed[name] = struct{}{}
		}
	}
	var hidden []string
	for name := range headers {
		lower := strings.ToLower(name)
		if lower == "set-cookie" || lower == "set-cookie2" {
			hidden = append(hidden, name)
			continue
		}
		if isCORSSafelistedResponseHeader(lower) || exposeAll {
			continue
		}
		if _, ok := exposed[lower]; ok {
			continue
		}
		hidden = append(hidden, name)
	}
	sort.Strings(hidden)
	return hidden
}

func isSimpleCORSMethod(method string) bool {
	switch strings.ToUpper(method) {
	case http.MethodGet, http.MethodHead, http.MethodPost:
		return true
	default:
		return false
	}
}

func isBrowserControlledCORSHeader(name string) bool {
	if strings.HasPrefix(name, "sec-") || strings.HasPrefix(name, "proxy-") {
		return true
	}
	switch name {
	case "accept-encoding", "access-control-request-headers", "access-control-request-method", "connection", "content-length", "cookie", "host", "origin", "referer", "te", "trailer", "transfer-encoding", "upgrade", "user-agent":
		return true
	default:
		return false
	}
}

func isCORSSafelistedRequestHeader(name, value string) bool {
	if len(value) > corsSafelistValueLengthLimit {
		return false
	}
	switch name {
	case "accept":
		return !containsCORSUnsafeRequestHeaderByte(value)
	case "accept-language", "content-language":
		return isCORSLanguageHeaderValue(value)
	case "content-type":
		if containsCORSUnsafeRequestHeaderByte(value) {
			return false
		}
		switch corsMIMEEssence(value) {
		case "application/x-www-form-urlencoded", "multipart/form-data", "text/plain":
			return true
		default:
			return false
		}
	case "range":
		return isCORSSimpleRangeHeaderValue(value)
	default:
		return false
	}
}

func containsCORSUnsafeRequestHeaderByte(value string) bool {
	for i := 0; i < len(value); i++ {
		b := value[i]
		if b < 0x20 && b != '\t' || b == 0x7f {
			return true
		}
		switch b {
		case '"', '(', ')', ':', '<', '>', '?', '@', '[', '\\', ']', '{', '}':
			return true
		}
	}
	return false
}

func isCORSLanguageHeaderValue(value string) bool {
	for i := 0; i < len(value); i++ {
		b := value[i]
		switch {
		case b >= '0' && b <= '9', b >= 'A' && b <= 'Z', b >= 'a' && b <= 'z':
		case b == ' ', b == '*', b == ',', b == '-', b == '.', b == ';', b == '=':
		default:
			return false
		}
	}
	return true
}

func corsMIMEEssence(value string) string {
	essence := strings.ToLower(strings.Trim(strings.Split(value, ";")[0], " \t\r\n"))
	mediaType, subtype, ok := strings.Cut(essence, "/")
	if !ok || !isHTTPToken(mediaType) || !isHTTPToken(subtype) {
		return ""
	}
	return essence
}

func isHTTPToken(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		b := value[i]
		switch {
		case b >= '0' && b <= '9', b >= 'A' && b <= 'Z', b >= 'a' && b <= 'z':
		case strings.IndexByte("!#$%&'*+-.^_`|~", b) >= 0:
		default:
			return false
		}
	}
	return true
}

func isCORSSimpleRangeHeaderValue(value string) bool {
	rest, ok := strings.CutPrefix(value, "bytes=")
	if !ok {
		return false
	}
	start, end, ok := strings.Cut(rest, "-")
	if !ok || start == "" || !isASCIIDigits(start) || end != "" && !isASCIIDigits(end) {
		return false
	}
	if end == "" {
		return true
	}
	startValue, err := strconv.ParseUint(start, 10, 64)
	if err != nil {
		return false
	}
	endValue, err := strconv.ParseUint(end, 10, 64)
	return err == nil && startValue <= endValue
}

func isASCIIDigits(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return value != ""
}

func isCORSSafelistedResponseHeader(name string) bool {
	switch name {
	case "cache-control", "content-language", "content-length", "content-type", "expires", "last-modified", "pragma":
		return true
	default:
		return false
	}
}

func corsHeaderAllowsToken(headerValue, token string, wildcardAllowed bool) bool {
	token = strings.ToLower(strings.TrimSpace(token))
	wildcardCoversToken := wildcardAllowed && token != "authorization"
	for part := range strings.SplitSeq(headerValue, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		if part == token || part == "*" && wildcardCoversToken {
			return true
		}
	}
	return false
}
