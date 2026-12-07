package payment

import (
	"crypto/md5" // #nosec G501 -- проверка протокольной подписи Robokassa.
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/config"
	"github.com/polarizer700/quizelive-backend/internal/domain"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
)

func TestRobokassaPaymentAndNotifications(t *testing.T) {
	provider := NewRobokassa(&config.Config{
		KassaMerchantLogin: "shop",
		KassaPassword1:     "test-pass-1",
		KassaPassword2:     "test-pass-2",
		KassaTestMode:      true,
		KassaHashAlgorithm: "md5",
	})
	order := entity.BillingOrder{
		ID:            uuid.New(),
		InvoiceID:     42,
		TitleSnapshot: "Пивная викторина",
		AmountKopecks: 49900,
	}

	paymentURL, err := provider.PaymentURL(order)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(paymentURL)
	if err != nil {
		t.Fatal(err)
	}
	params := parsed.Query()
	if params.Get("IsTest") != "1" || params.Get("OutSum") != "499.00" || params.Get("InvId") != "42" {
		t.Fatalf("unexpected payment params: %v", params)
	}
	expected := signatureMD5("shop:499.00:42:" + url.QueryEscape(params.Get("Receipt")) + ":test-pass-1")
	if params.Get("SignatureValue") != expected {
		t.Fatalf("signature %q, want %q", params.Get("SignatureValue"), expected)
	}

	result := url.Values{
		"OutSum":         {"499.000000"},
		"InvId":          {"42"},
		"SignatureValue": {signatureMD5("499.000000:42:test-pass-2")},
	}
	invoiceID, amount, err := provider.VerifyResult(result)
	if err != nil {
		t.Fatal(err)
	}
	if invoiceID != 42 || amount != 49900 {
		t.Fatalf("invoice %d amount %d", invoiceID, amount)
	}

	result.Set("SignatureValue", "invalid")
	if _, _, err = provider.VerifyResult(result); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("invalid signature error %v", err)
	}

	success := url.Values{
		"OutSum":         {"499.00"},
		"InvId":          {"42"},
		"SignatureValue": {signatureMD5("499.00:42:test-pass-1")},
	}
	if invoiceID, err = provider.VerifySuccess(success); err != nil || invoiceID != 42 {
		t.Fatalf("success invoice %d error %v", invoiceID, err)
	}
}

func TestParseKopecks(t *testing.T) {
	for input, expected := range map[string]int64{"499.00": 49900, "499.000000": 49900, "0.01": 1} {
		actual, err := parseKopecks(input)
		if err != nil || actual != expected {
			t.Fatalf("parse %q = %d, %v; want %d", input, actual, err, expected)
		}
	}
	if _, err := parseKopecks("1.001"); err == nil {
		t.Fatal("expected fractional kopeck error")
	}
}

func signatureMD5(value string) string {
	return strings.ToUpper(fmt.Sprintf("%x", md5.Sum([]byte(value)))) // #nosec G401 -- тест протокола Robokassa.
}
