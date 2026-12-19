package bankipg

import (
	"context"
	"encoding/xml"
	"strconv"
)

const envelopeNS = "http://schemas.xmlsoap.org/soap/envelope/"

type parsianData struct {
	LoginAccount string
	Token        int64 `xml:",omitempty"`
	OrderID      int64 `xml:"OrderId,omitempty"`
	Amount       int64
}
type saleData struct {
	LoginAccount string
	Amount       int64
	OrderID      int64  `xml:"OrderId"`
	Callback     string `xml:"CallBackUrl"`
}
type soapOperation struct {
	XMLName xml.Name
	Data    any `xml:"requestData"`
}

type parsianResult struct {
	Status     *int
	Token, RRN int64
}

func (c Client) parsian(ctx context.Context, service, op string, data any) (parsianResult, error) {
	var result parsianResult
	path := "/NewIPGServices/" + service + "/" + service + "Service"
	ns := "https://pec.Shaparak.ir" + path
	// The operation owns the default namespace; SOAP Body inherits Envelope's namespace.
	header := []byte(`<Envelope xmlns="` + envelopeNS + `"><Body>`)
	payload, err := xml.Marshal(soapOperation{XMLName: xml.Name{Space: ns, Local: op}, Data: data})
	if err != nil {
		return result, err
	}
	body := append(header, payload...)
	body = append(body, []byte("</Body></Envelope>")...)
	raw, err := c.post(ctx, "https://pec.shaparak.ir"+path+".asmx", "text/xml; charset=utf-8", ns+"/"+op, body)
	if err != nil {
		return result, err
	}
	var response struct {
		XMLName xml.Name `xml:"http://schemas.xmlsoap.org/soap/envelope/ Envelope"`
		Body    struct {
			Operation struct {
				XMLName xml.Name
				Result  struct {
					XMLName xml.Name
					parsianResult
				} `xml:",any"`
			} `xml:",any"`
		} `xml:"http://schemas.xmlsoap.org/soap/envelope/ Body"`
	}
	if xml.Unmarshal(raw, &response) != nil {
		return result, errResponse
	}
	reply := response.Body.Operation
	if reply.XMLName != (xml.Name{Space: ns, Local: op + "Response"}) || reply.Result.XMLName != (xml.Name{Space: ns, Local: op + "Result"}) || reply.Result.Status == nil {
		return result, errResponse
	}
	return reply.Result.parsianResult, nil
}
func (c Client) ParsianRequest(ctx context.Context, pin string, p Payment) (string, error) {
	result, err := c.parsian(ctx, "Sale", "SalePaymentRequest", saleData{pin, p.Amount, p.OrderID, p.Callback})
	if err != nil {
		return "", err
	}
	if *result.Status != 0 && result.Token <= 0 {
		return "", ErrRejected
	}
	if *result.Status != 0 || result.Token <= 0 {
		return "", errResponse
	}
	return strconv.FormatInt(result.Token, 10), nil
}
func (c Client) ParsianVerify(ctx context.Context, pin, token string, p Payment) (bool, error) {
	if RedirectURL("parsian", token) == "" {
		return false, errResponse
	}
	n, _ := strconv.ParseInt(token, 10, 64)
	result, err := c.parsian(ctx, "Confirm", "ConfirmPaymentWithAmount", parsianData{LoginAccount: pin, Token: n, OrderID: p.OrderID, Amount: p.Amount})
	if err != nil {
		return false, err
	}
	return *result.Status == 0 && result.RRN > 0 && result.Token == n, nil
}
