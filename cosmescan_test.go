package main

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

type testTransport func(*http.Request) (*http.Response, error)

func (transport testTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestDecodeBatch(t *testing.T) {
	remaining := 15
	tests := []struct {
		name       string
		statusCode int
		body       string
		want       BatchResult
		wantError  string
		retryAfter string
	}{
		{
			name: "Dior 5C39", statusCode: http.StatusOK,
			body: `{"status":"FRESH","datePrecision":"month","statusLabel":"Свежий & Оптимальный","productionDateFormatted":"Март 2025","expiryDateFormatted":"Март 2028","expiryDate":"2028-03-01","remainingMonths":15,"unopenedShelfLifeMonths":36,"defaultPaoMonths":24}`,
			want: BatchResult{
				Status: "FRESH", DatePrecision: "month", ExpiryDateISO: "2028-03-01", RemainingMonths: &remaining,
				ProductionDate: "Март 2025", ExpiryDate: "Март 2028",
				ShelfLifeMonths: 36, PAOMonths: 24,
			},
		},
		{
			name: "unmapped", statusCode: http.StatusOK,
			body: `{"status":"UNMAPPED","productionDateFormatted":null}`,
			want: BatchResult{Status: "UNMAPPED"},
		},
		{
			name: "Dior ZZZZ", statusCode: http.StatusBadRequest,
			body: `{"error":"DECODE_FAILED","message":"Code \"ZZZZ\" ne contient aucun chiffre : les codes de lot Christian Dior incluent au moins un chiffre."}`,
			want: BatchResult{Status: "UNMAPPED"},
		},
		{
			name: "other bad request", statusCode: http.StatusBadRequest,
			body: `{"error":"OTHER"}`, wantError: "HTTP 400",
		},
		{
			name: "rate limited", statusCode: http.StatusTooManyRequests,
			wantError: "превышен лимит запросов", retryAfter: "40",
		},
		{
			name: "service unavailable", statusCode: http.StatusServiceUnavailable,
			wantError: "HTTP 503",
		},
		{
			name: "malformed JSON", statusCode: http.StatusOK, body: "{",
			wantError: "unexpected EOF",
		},
		{
			name: "missing status", statusCode: http.StatusOK, body: "{}",
			wantError: "не вернул статус",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			original := cosmeScanClient
			t.Cleanup(func() { cosmeScanClient = original })
			code := "5C39"
			switch test.name {
			case "unmapped":
				code = "A+B&?"
			case "Dior ZZZZ":
				code = "ZZZZ"
			}
			cosmeScanClient = &http.Client{Transport: testTransport(func(request *http.Request) (*http.Response, error) {
				query := request.URL.Query()
				if request.Method != http.MethodGet || request.URL.Path != "/v1/decode" ||
					query.Get("brand") != "dior" || query.Get("code") != code || query.Get("lang") != "ru" {
					t.Fatalf("unexpected request: %s %s", request.Method, request.URL)
				}
				return &http.Response{
					StatusCode: test.statusCode,
					Header:     http.Header{"Retry-After": {test.retryAfter}},
					Body:       io.NopCloser(strings.NewReader(test.body)),
				}, nil
			})}

			got, err := decodeBatch("dior", code)
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("error = %v, want %q", err, test.wantError)
				}
				if test.statusCode == http.StatusTooManyRequests {
					var rateLimit *decodeRateLimitError
					if !errors.As(err, &rateLimit) || rateLimit.retryAfter != 40*time.Second {
						t.Fatalf("error = %#v, want rate limit with a 40-second delay", err)
					}
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, test.want) {
				t.Fatalf("decodeBatch() = %+v, %v; want %+v", got, err, test.want)
			}
		})
	}
}

func TestRetryAfterDelay(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	for value, want := range map[string]time.Duration{
		"40": 40 * time.Second,
		now.Add(2 * time.Minute).Format(http.TimeFormat): 2 * time.Minute,
		now.Add(-time.Minute).Format(http.TimeFormat):    0,
		"":        0,
		"unknown": 0,
	} {
		if got := retryAfterDelay(value, now); got != want {
			t.Errorf("retryAfterDelay(%q) = %s, want %s", value, got, want)
		}
	}
}
