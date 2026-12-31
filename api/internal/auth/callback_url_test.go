package auth

import "testing"

func TestValidateCallbackURL(t *testing.T) {
	h := &AuthHandler{config: HandlerConfig{FrontendURL: "https://shopmon.example.com"}}
	cases := map[string]bool{
		"":                                       true,
		"https://shopmon.example.com/app":        true,
		"https://SHOPMON.example.com/app":        true,
		"http://shopmon.example.com/app":         false,
		"https://evil.example.com/app":           false,
		"https://shopmon.example.com.evil.test/": false,
		"javascript:alert(1)":                    false,
	}
	for callbackURL, want := range cases {
		if got := h.validateCallbackURL(callbackURL); got != want {
			t.Errorf("validateCallbackURL(%q) = %v, want %v", callbackURL, got, want)
		}
	}
}
