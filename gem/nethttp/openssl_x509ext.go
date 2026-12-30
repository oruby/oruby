package nethttp

import (
	"crypto/x509"
	"encoding/asn1"
	"fmt"
	"net"
	"strings"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

// rawNameToRuby is the OpenSSL::X509::Name of a DER name
func rawNameToRuby(mrb *rt.MrbState, raw []byte) rt.Value {
	obj := mrb.ObjAlloc(rt.MrbTTCData, rb.ClassPath(mrb, "OpenSSL::X509::Name"))
	rb.Set(mrb, obj.Value(), parseRawName(raw))
	return obj.Value()
}

// parseRawName reads a DER name with its entries' string types, which
// crypto/x509's pkix.Name drops
func parseRawName(raw []byte) *x509Name {
	type entry struct {
		Type  asn1.ObjectIdentifier
		Value asn1.RawValue
	}
	type entrySET []entry
	var seq []entrySET
	n := &x509Name{}
	if _, err := asn1.Unmarshal(raw, &seq); err != nil {
		return n
	}
	for _, set := range seq {
		for _, e := range set {
			n.entries = append(n.entries, x509NameEntry{
				key: nameKey(e.Type), val: string(e.Value.Bytes), asn1Type: e.Value.Tag, oid: e.Type,
			})
		}
	}
	return n
}

// nameKey is OpenSSL's short name of a name's field, else its dotted number
func nameKey(oid asn1.ObjectIdentifier) string {
	for k, info := range x509NameOIDs {
		if info.oid.Equal(oid) && k != "commonName" && k != "countryName" {
			return k
		}
	}
	return oid.String()
}

// canonical is what OpenSSL compares names by: every value in UTF-8, without
// regard to case or to how much white space there is
func (n *x509Name) canonical() []byte {
	type entry struct {
		Type  asn1.ObjectIdentifier
		Value string `asn1:"utf8"`
	}
	var out []byte
	for _, e := range n.entries {
		v := []byte(strings.Join(strings.FieldsFunc(e.val, func(r rune) bool { return r == ' ' || r >= '\t' && r <= '\r' }), " "))
		for i, c := range v {
			if 'A' <= c && c <= 'Z' {
				v[i] = c + 'a' - 'A'
			}
		}
		der, err := asn1.MarshalWithParams([]entry{{e.oid, strings.ToValidUTF8(string(v), "?")}}, "set")
		if err != nil {
			continue
		}
		out = append(out, der...)
	}
	return out
}

// extensionNames are OpenSSL's short names of certificate extensions
var extensionNames = map[string]string{
	"2.5.29.14": "subjectKeyIdentifier", "2.5.29.15": "keyUsage", "2.5.29.17": "subjectAltName", "2.5.29.18": "issuerAltName",
	"2.5.29.19": "basicConstraints", "2.5.29.30": "nameConstraints", "2.5.29.31": "crlDistributionPoints",
	"2.5.29.32": "certificatePolicies", "2.5.29.35": "authorityKeyIdentifier", "2.5.29.36": "policyConstraints",
	"2.5.29.37": "extendedKeyUsage", "1.3.6.1.5.5.7.1.1": "authorityInfoAccess", "1.3.6.1.4.1.11129.2.4.2": "ct_precert_scts",
}

func (e *x509Ext) number() string {
	for oid, name := range extensionNames {
		if name == e.oid {
			return oid
		}
	}
	return e.oid
}

// parsedExtensions are the extensions of a signed certificate
func parsedExtensions(c *x509.Certificate) []*x509Ext {
	out := make([]*x509Ext, len(c.Extensions))
	for i, e := range c.Extensions {
		oid := e.Id.String()
		if n := extensionNames[oid]; n != "" {
			oid = n
		}
		out[i] = &x509Ext{oid: oid, critical: e.Critical, der: e.Value, value: extensionText(oid, e.Value, c)}
	}
	return out
}

// extensionText is the value of an extension as X509V3_EXT_print has it; of
// one not known here, its bytes in hex
func extensionText(name string, der []byte, c *x509.Certificate) string {
	switch name {
	case "basicConstraints":
		text := "CA:FALSE"
		if c.IsCA {
			text = "CA:TRUE"
		}
		if c.MaxPathLen > 0 || c.MaxPathLenZero {
			text += fmt.Sprintf(", pathlen:%d", c.MaxPathLen)
		}
		return text
	case "keyUsage":
		var out []string
		for i, n := range []string{"Digital Signature", "Non Repudiation", "Key Encipherment", "Data Encipherment", "Key Agreement", "Certificate Sign", "CRL Sign", "Encipher Only", "Decipher Only"} {
			if c.KeyUsage&(1<<i) != 0 {
				out = append(out, n)
			}
		}
		return strings.Join(out, ", ")
	case "extendedKeyUsage":
		names := map[string]string{
			"1.3.6.1.5.5.7.3.1": "TLS Web Server Authentication", "1.3.6.1.5.5.7.3.2": "TLS Web Client Authentication",
			"1.3.6.1.5.5.7.3.3": "Code Signing", "1.3.6.1.5.5.7.3.4": "E-mail Protection",
			"1.3.6.1.5.5.7.3.8": "Time Stamping", "1.3.6.1.5.5.7.3.9": "OCSP Signing", "2.5.29.37.0": "Any Extended Key Usage",
		}
		var oids []asn1.ObjectIdentifier
		if _, err := asn1.Unmarshal(der, &oids); err == nil {
			var out []string
			for _, o := range oids {
				if n := names[o.String()]; n != "" {
					out = append(out, n)
				} else {
					out = append(out, o.String())
				}
			}
			return strings.Join(out, ", ")
		}
	case "subjectKeyIdentifier":
		return colonHex(c.SubjectKeyId)
	case "authorityKeyIdentifier":
		if len(c.AuthorityKeyId) > 0 {
			return colonHex(c.AuthorityKeyId)
		}
	case "subjectAltName":
		var names []asn1.RawValue
		if _, err := asn1.Unmarshal(der, &names); err == nil {
			var out []string
			for _, n := range names {
				out = append(out, generalName(n))
			}
			return strings.Join(out, ", ")
		}
	}
	return colonHex(der)
}

func generalName(n asn1.RawValue) string {
	switch n.Tag {
	case 1:
		return "email:" + string(n.Bytes)
	case 2:
		return "DNS:" + string(n.Bytes)
	case 6:
		return "URI:" + string(n.Bytes)
	case 7:
		if len(n.Bytes) == net.IPv6len {
			parts := make([]string, 8)
			for i := range parts {
				parts[i] = fmt.Sprintf("%X", int(n.Bytes[2*i])<<8|int(n.Bytes[2*i+1]))
			}
			return "IP Address:" + strings.Join(parts, ":")
		}
		return "IP Address:" + net.IP(n.Bytes).String()
	}
	return "othername:<unsupported>"
}

func colonHex(b []byte) string {
	parts := make([]string, len(b))
	for i, x := range b {
		parts[i] = fmt.Sprintf("%02X", x)
	}
	return strings.Join(parts, ":")
}
