package urlpolicy

import (
	"net/netip"
	"testing"
)

func TestParsePublicAcceptsOrdinaryEndpoints(t *testing.T) {
	for _, raw := range []string{
		"https://example.com/rules.mrs",
		"http://example.com:8080/rules.txt?token=abc",
		"https://[2606:4700:4700::1111]/rules",
	} {
		if _, err := ParsePublic(raw); err != nil {
			t.Errorf("ParsePublic(%q) = %v", raw, err)
		}
	}
}

func TestParsePublicRejectsUnsafeEndpoints(t *testing.T) {
	for _, raw := range []string{
		"",
		"/rules.mrs",
		"ftp://example.com/rules.mrs",
		"https://user:pass@example.com/rules.mrs",
		"https://example.com/rules.mrs#fragment",
		"https://example.com:/rules.mrs",
		"https://example.com:0/rules.mrs",
		"http://localhost/rules.mrs",
		"http://rules.localhost/rules.mrs",
		"http://127.0.0.1/rules.mrs",
		"http://10.0.0.1/rules.mrs",
		"http://169.254.1.1/rules.mrs",
		"http://198.51.100.1/rules.mrs",
		"http://[::1]/rules.mrs",
		"http://[::ffff:192.168.1.1]/rules.mrs",
	} {
		if _, err := ParsePublic(raw); err == nil {
			t.Errorf("ParsePublic(%q) was accepted", raw)
		}
	}
}

func TestPublicIPClassifiesMappedAndSpecialUse(t *testing.T) {
	for _, raw := range []string{"93.184.216.34", "2606:4700:4700::1111"} {
		if !PublicIP(netip.MustParseAddr(raw)) {
			t.Errorf("expected %s to be public", raw)
		}
	}
	for _, raw := range []string{
		"0.0.0.0", "10.1.2.3", "100.64.0.1", "127.0.0.1", "169.254.1.1",
		"192.0.2.1", "198.18.0.1", "198.51.100.1", "203.0.113.1", "224.0.0.1",
		"::1", "::ffff:192.168.1.1", "2001:db8::1", "fc00::1", "fe80::1", "ff02::1",
	} {
		if PublicIP(netip.MustParseAddr(raw)) {
			t.Errorf("expected %s to be refused", raw)
		}
	}
}

func TestScreenAddressesRefusesMixedAnswers(t *testing.T) {
	public := netip.MustParseAddr("93.184.216.34")
	private := netip.MustParseAddr("10.0.0.1")
	if err := ScreenAddresses([]netip.Addr{public}); err != nil {
		t.Fatalf("public answer refused: %v", err)
	}
	if err := ScreenAddresses([]netip.Addr{public, private}); err == nil {
		t.Fatal("mixed public/non-public answer was accepted")
	}
	if err := ScreenAddresses(nil); err == nil {
		t.Fatal("empty answer was accepted")
	}
}
