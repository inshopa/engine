package bankipg

import "testing"

func TestSadadSignature(t *testing.T) {
	credential := SadadCredential{MerchantID: "111", TerminalID: "777", Key: "MTIzNDU2Nzg5MDEyMzQ1Njc4OTAxMjM0"}
	// Independent OpenSSL des-ede3-ecb vectors for the request and verification inputs.
	for input, want := range map[string]string{"777;12;110000": "bZl1cg5Q8S6SiLwLE0LHSA==", "bank-token": "+2x83yyKlS5Xoe9/KnnMvw=="} {
		got, err := credential.sign(input)
		if err != nil || got != want {
			t.Fatalf("unexpected signature for %s", input)
		}
	}
}
