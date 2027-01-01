package bankipg

import (
	"bytes"
	"context"
	"encoding/xml"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const MellatStartURL = "https://bpm.shaparak.ir/pgwchannel/startpay.mellat"
const mellatNamespace = "http://interfaces.core.sw.bps.com/"

var mellatToken = regexp.MustCompile("^[a-zA-Z0-9]{1,128}$")

func ValidMellatToken(token string) bool { return mellatToken.MatchString(token) }

type MellatCredential struct {
	Terminal           int64
	Username, Password string
}

func (c MellatCredential) Valid() bool {
	return c.Terminal > 0 && strings.TrimSpace(c.Username) != "" && len(c.Username) <= 500 && c.Password != "" && len(c.Password) <= 512
}

// Mellat's document/literal WSDL qualifies the operation but leaves its parameters unqualified.
type mellatOperation struct {
	XMLName     xml.Name
	Namespace   string `xml:"xmlns:m,attr"`
	Terminal    int64  `xml:"terminalId"`
	Username    string `xml:"userName"`
	Password    string `xml:"userPassword"`
	OrderID     int64  `xml:"orderId"`
	Amount      int64  `xml:"amount,omitempty"`
	Date        string `xml:"localDate,omitempty"`
	Time        string `xml:"localTime,omitempty"`
	Callback    string `xml:"callBackUrl,omitempty"`
	PayerID     string `xml:"payerId,omitempty"`
	SaleOrderID int64  `xml:"saleOrderId,omitempty"`
	Receipt     int64  `xml:"saleReferenceId,omitempty"`
}

func (c Client) mellatCall(ctx context.Context, method string, cred MellatCredential, op mellatOperation) (string, error) {
	op.XMLName = xml.Name{Local: "m:" + method}
	op.Namespace, op.Terminal, op.Username, op.Password = mellatNamespace, cred.Terminal, cred.Username, cred.Password
	data, err := xml.Marshal(op)
	if err != nil {
		return "", err
	}
	var body bytes.Buffer
	body.WriteString(`<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body>`)
	body.Write(data)
	body.WriteString(`</soap:Body></soap:Envelope>`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://bpm.shaparak.ir/pgwchannel/services/pgw", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "text/xml; charset=utf-8")
	req.Header.Set("SOAPAction", `""`)
	data, err = c.send(req)
	if err != nil {
		return "", err
	}
	var envelope struct {
		XMLName xml.Name `xml:"http://schemas.xmlsoap.org/soap/envelope/ Envelope"`
		Body    struct {
			Responses []struct {
				XMLName xml.Name
				Value   []string `xml:"return"`
			} `xml:",any"`
		} `xml:"http://schemas.xmlsoap.org/soap/envelope/ Body"`
	}
	if xml.Unmarshal(data, &envelope) != nil || len(envelope.Body.Responses) != 1 {
		return "", errResponse
	}
	response := envelope.Body.Responses[0]
	if response.XMLName != (xml.Name{Space: mellatNamespace, Local: method + "Response"}) || len(response.Value) != 1 {
		return "", errResponse
	}
	return strings.TrimSpace(response.Value[0]), nil
}
func (c Client) MellatRequest(ctx context.Context, cred MellatCredential, p Payment) (string, error) {
	zone, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		return "", err
	}
	now := time.Now().In(zone)
	value, err := c.mellatCall(ctx, "bpPayRequest", cred, mellatOperation{OrderID: p.OrderID, Amount: p.Amount, Date: now.Format("20060102"), Time: now.Format("150405"), Callback: p.Callback, PayerID: "0"})
	if err != nil {
		return "", err
	}
	code, token, _ := strings.Cut(value, ",")
	if code == "0" && ValidMellatToken(token) {
		return token, nil
	}
	switch code {
	case "21", "24", "25", "31", "32", "62", "421":
		return "", ErrRejected
	}
	return "", errResponse
}

func (c Client) MellatVerify(ctx context.Context, cred MellatCredential, order, receipt int64) (bool, error) {
	op := mellatOperation{OrderID: order, SaleOrderID: order, Receipt: receipt}
	value, err := c.mellatCall(ctx, "bpVerifyRequest", cred, op)
	if err != nil {
		// Inquiry resolves an uncertain verification using the very same order and receipt.
		value, err = c.mellatCall(ctx, "bpInquiryRequest", cred, op)
	}
	if err != nil {
		return false, err
	}
	switch value {
	case "0", "43":
		return true, nil
	case "42":
		return false, nil
	default:
		return false, errResponse
	}
}
func (c Client) MellatSettle(ctx context.Context, cred MellatCredential, order, receipt int64) (bool, error) {
	value, err := c.mellatCall(ctx, "bpSettleRequest", cred, mellatOperation{OrderID: order, SaleOrderID: order, Receipt: receipt})
	return value == "0" || value == "45", err
}
