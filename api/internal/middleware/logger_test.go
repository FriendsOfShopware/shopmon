package middleware

import "testing"

func TestRedactTokenPath(t *testing.T) {
	cases := map[string]string{
		"/account/forgot-password/abc123":    "/account/forgot-password/[redacted]",
		"/account/confirm/abc123?x=1":        "/account/confirm/[redacted]",
		"/app/organizations/accept/tok":      "/app/organizations/accept/[redacted]",
		"/app/organizations/reject/tok/":     "/app/organizations/reject/[redacted]/",
		"/account/forgot-password":           "/account/forgot-password",
		"/api/environments/1?sitespeed=true": "/api/environments/1?sitespeed=true",
		"/app/shops":                         "/app/shops",
	}
	for in, want := range cases {
		if got := RedactTokenPath(in); got != want {
			t.Errorf("RedactTokenPath(%q) = %q, want %q", in, got, want)
		}
	}
}
