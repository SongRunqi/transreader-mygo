package main

import "testing"

// TestAPIErrorMessageReadsTheProvidersWords checks that a JSON error becomes a
// sentence for the card, not the whole document.
func TestAPIErrorMessageReadsTheProvidersWords(t *testing.T) {
	body := []byte(`{"error":{"message":"Authentication Fails, Your api key: ****a477 is invalid","type":"authentication_error","param":null,"code":"invalid_request_error"}}`)
	got := apiErrorMessage(body)
	want := "Authentication Fails, Your api key: ****a477 is invalid"
	if got != want {
		t.Fatalf("apiErrorMessage = %q, want %q", got, want)
	}

	if got := apiErrorMessage([]byte("plain text failure")); got != "plain text failure" {
		t.Errorf("plain text = %q", got)
	}
	if got := apiErrorMessage(nil); got == "" {
		t.Error("empty body gave an empty message")
	}
	if got := apiErrorMessage([]byte(`{"message":"quota exceeded"}`)); got != "quota exceeded" {
		t.Errorf("top-level message = %q", got)
	}
}
