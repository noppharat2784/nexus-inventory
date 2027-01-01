package main

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"unicode/utf8"
)

func decodeJSONObject(body io.Reader, dst any) error {
	decoder := json.NewDecoder(body)
	var object json.RawMessage
	if err := decoder.Decode(&object); err != nil {
		return err
	}
	if object[0] != '{' || decoder.Decode(new(json.RawMessage)) != io.EOF {
		return errors.New("expected exactly one JSON object")
	}
	return json.Unmarshal(object, dst)
}

func validActualStock(stock int) bool {
	return stock >= 0 && stock <= math.MaxInt32
}

func productMetadataError(sku, name string, price float64) string {
	switch {
	case sku == "":
		return "sku is required"
	case utf8.RuneCountInString(sku) > 50:
		return "sku must be at most 50 characters"
	case name == "":
		return "product_name is required"
	case utf8.RuneCountInString(name) > 150:
		return "product_name must be at most 150 characters"
	case price < 0:
		return "price must be >= 0"
	// DECIMAL(10,2) rounds to two decimal places before checking precision.
	// This is the first positive value that rounds to 100000000.00.
	case price >= 99999999.995:
		return "price exceeds the supported range"
	}
	return ""
}

func tenantNameError(name string) string {
	switch {
	case name == "":
		return "tenant_name is required"
	case utf8.RuneCountInString(name) > 100:
		return "tenant_name must be at most 100 characters"
	}
	return ""
}
