package docker

import "testing"

func TestValidators(t *testing.T) {
	if ValidateName("pwnbox-1") != nil {
		t.Fatal("expected valid name")
	}
	if ValidateName("-rm") == nil {
		t.Fatal("expected leading dash to fail")
	}
	if ValidateName("foo;id") == nil {
		t.Fatal("expected semicolon to fail")
	}
	if ValidateImage("ghcr.io/0xf61/taka:pwnbox") != nil {
		t.Fatal("expected valid image")
	}
	if ValidateImage("-it") == nil || ValidateImage("foo/../bar") == nil {
		t.Fatal("expected bad image to fail")
	}
	if ValidateShell("/usr/bin/fish") != nil {
		t.Fatal("expected valid shell")
	}
	if ValidateShell("sh -c id") == nil {
		t.Fatal("expected non-absolute shell to fail")
	}
	if ValidateCIDR("10.77.0.0/24") != nil {
		t.Fatal("expected valid CIDR")
	}
	if ValidateCIDR("-bad") == nil {
		t.Fatal("expected bad CIDR to fail")
	}
}
