package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const cosmeScanBaseURL = "https://cosmescan.com"

type Brand struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
	API  string `json:"api"`
}

var cosmeScanClient = &http.Client{Timeout: 15 * time.Second}

func fetchBrands() ([]Brand, error) {
	response, err := cosmeScanClient.Get(
		cosmeScanBaseURL + "/api/v1/brands.json",
	)

	if err != nil {
		return nil, err
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"CosmeScan вернул HTTP %d",
			response.StatusCode,
		)
	}

	var brands []Brand

	err = json.NewDecoder(response.Body).Decode(&brands)

	if err != nil {
		return nil, err
	}

	return brands, nil
}

const cosmeScanDecodeURL = "https://cosmescan-vision.guillaumefric0.workers.dev/v1/decode"

type decodeRateLimitError struct {
	retryAfter time.Duration
}

func (e *decodeRateLimitError) Error() string {
	return "CosmeScan: превышен лимит запросов"
}

func retryAfterDelay(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if deadline, err := http.ParseTime(value); err == nil {
		return max(0, deadline.Sub(now))
	}
	return 0
}

const batchStatusUnmapped = "UNMAPPED"

type BatchResult struct {
	Status          string `json:"status"`
	DatePrecision   string `json:"datePrecision"`
	ProductionDate  string `json:"productionDateFormatted"`
	ExpiryDate      string `json:"expiryDateFormatted"`
	ExpiryDateISO   string `json:"expiryDate"`
	RemainingMonths *int   `json:"remainingMonths"`
	ShelfLifeMonths int    `json:"unopenedShelfLifeMonths"`
	PAOMonths       int    `json:"defaultPaoMonths"`
}

func decodeBatch(brandID, code string) (BatchResult, error) {
	query := url.Values{
		"brand": {brandID},
		"code":  {code},
		"lang":  {"ru"},
	}
	var result BatchResult
	response, err := cosmeScanClient.Get(cosmeScanDecodeURL + "?" + query.Encode())
	if err != nil {
		return result, err
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest:
		var failure struct {
			Code string `json:"error"`
		}
		if err := json.NewDecoder(response.Body).Decode(&failure); err == nil && failure.Code == "DECODE_FAILED" {
			return BatchResult{Status: batchStatusUnmapped}, nil
		}
		return result, fmt.Errorf("CosmeScan вернул HTTP %d", response.StatusCode)
	case http.StatusTooManyRequests:
		return result, &decodeRateLimitError{retryAfter: retryAfterDelay(response.Header.Get("Retry-After"), time.Now())}
	default:
		return result, fmt.Errorf("CosmeScan вернул HTTP %d", response.StatusCode)
	}

	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return result, err
	}
	if result.Status == "" {
		return result, errors.New("CosmeScan не вернул статус расшифровки")
	}
	return result, nil
}
