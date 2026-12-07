package backup

import (
	"strings"
	"testing"
)

func TestMask(t *testing.T) {
	in := `hostname sw1
enable secret 9 $9$abcdef
username admin privilege 15 secret 9 $9$zzz
snmp-server community public RO
interface Gi1/0/1
 description uplink to fw1
 ip ospf message-digest-key 1 md5 7 0822455D0A16
 ip address 10.0.0.1 255.255.255.0
config system admin
    edit "admin"
        set password ENC SH2abcdef==
        set psksecret ENC xyz
    next
-----BEGIN RSA PRIVATE KEY-----
MIIEowIBAAKCAQEA
-----END RSA PRIVATE KEY-----
end
`
	out := string(Mask([]byte(in)))
	for _, leak := range []string{"$9$abcdef", "$9$zzz", "SH2abcdef", "xyz", "MIIEow", "0822455D0A16", "RO\n"} {
		if strings.Contains(out, leak) && leak != "RO\n" {
			t.Errorf("%q leaked:\n%s", leak, out)
		}
	}
	for _, keep := range []string{"hostname sw1", "description uplink to fw1", "ip address 10.0.0.1 255.255.255.0", "edit \"admin\""} {
		if !strings.Contains(out, keep) {
			t.Errorf("%q was removed:\n%s", keep, out)
		}
	}
	if strings.Contains(out, "community public") {
		t.Errorf("community leaked:\n%s", out)
	}
}

func TestMaskInfobloxJSON(t *testing.T) {
	in := `{"_ref":"member/x","host_name":"gm1","tsig_key":"AbCd==","shared_secret":"s3cret","snmp_community":"public","name":"keep"}` + "\n"
	out := string(Mask([]byte(in)))
	for _, bad := range []string{"AbCd==", "s3cret", "public"} {
		if strings.Contains(out, bad) {
			t.Fatalf("%q left in %s", bad, out)
		}
	}
	if !strings.Contains(out, `"host_name":"gm1"`) || !strings.Contains(out, `"name":"keep"`) || !strings.Contains(out, `"tsig_key":"<hidden>"`) {
		t.Fatal(out)
	}
}

func TestMaskTechnitiumSettings(t *testing.T) {
	in := "### settings\n{\n  \"dnsServerDomain\": \"dns1.example.com\",\n  \"tsigKeys\": [\n    {\n      \"keyName\": \"k1\",\n      \"sharedSecret\": \"TOPSECRET==\"\n    }\n  ],\n  \"webServiceTlsCertificatePassword\": \"hunter2\"\n}\n"
	out := string(Mask([]byte(in)))
	if strings.Contains(out, "TOPSECRET") || strings.Contains(out, "hunter2") || !strings.Contains(out, "dns1.example.com") || !strings.Contains(out, `"sharedSecret": "<hidden>"`) {
		t.Fatal(out)
	}
}
