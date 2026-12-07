package payment

import (
	"crypto/md5" // #nosec G501 -- Robokassa использует выбранный в кабинете алгоритм подписи, не для паролей.
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math/big"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/polarizer700/quizelive-backend/internal/config"
	"github.com/polarizer700/quizelive-backend/internal/domain"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
)

const paymentEndpoint = "https://auth.robokassa.ru/Merchant/Index.aspx"

type Robokassa struct {
	merchantLogin string
	password1     string
	password2     string
	testMode      bool
	algorithm     string
}

func NewRobokassa(cfg *config.Config) *Robokassa {
	return &Robokassa{
		merchantLogin: cfg.KassaMerchantLogin,
		password1:     cfg.KassaPassword1,
		password2:     cfg.KassaPassword2,
		testMode:      cfg.KassaTestMode,
		algorithm:     strings.ToLower(cfg.KassaHashAlgorithm),
	}
}

func (r *Robokassa) PaymentURL(order entity.BillingOrder) (string, error) {
	if r.merchantLogin == "" || r.password1 == "" {
		return "", fmt.Errorf("robokassa merchant login and password 1 are required")
	}

	amount := formatAmount(order.AmountKopecks)
	receipt, err := json.Marshal(map[string]any{
		"items": []map[string]any{{
			"name":           order.TitleSnapshot,
			"quantity":       1,
			"sum":            amount,
			"payment_method": "full_payment",
			"payment_object": "service",
			"tax":            "none",
		}},
	})
	if err != nil {
		return "", err
	}

	invoiceID := strconv.FormatInt(order.InvoiceID, 10)
	description := order.TitleSnapshot
	if utf8.RuneCountInString(description) > 100 {
		description = string([]rune(description)[:100])
	}
	signature, err := r.sign(strings.Join([]string{
		r.merchantLogin,
		amount,
		invoiceID,
		url.QueryEscape(string(receipt)),
		r.password1,
	}, ":"))
	if err != nil {
		return "", err
	}

	params := url.Values{
		"MerchantLogin":  {r.merchantLogin},
		"OutSum":         {amount},
		"InvId":          {invoiceID},
		"Description":    {description},
		"Receipt":        {string(receipt)},
		"SignatureValue": {signature},
		"Culture":        {"ru"},
		"Encoding":       {"utf-8"},
	}
	if r.testMode {
		params.Set("IsTest", "1")
	}

	return paymentEndpoint + "?" + params.Encode(), nil
}

func (r *Robokassa) VerifyResult(values url.Values) (int64, int64, error) {
	if r.password2 == "" {
		return 0, 0, fmt.Errorf("robokassa password 2 is required")
	}

	invoiceID, amountKopecks, err := paymentValues(values)
	if err != nil {
		return 0, 0, err
	}
	expected, err := r.sign(strings.Join([]string{values.Get("OutSum"), values.Get("InvId"), r.password2}, ":"))
	if err != nil {
		return 0, 0, err
	}
	if !signaturesEqual(expected, values.Get("SignatureValue")) {
		return 0, 0, domain.ErrForbidden
	}

	return invoiceID, amountKopecks, nil
}

func (r *Robokassa) VerifySuccess(values url.Values) (int64, error) {
	if r.password1 == "" {
		return 0, fmt.Errorf("robokassa password 1 is required")
	}

	invoiceID, err := parseInvoiceID(values.Get("InvId"))
	if err != nil {
		return 0, err
	}
	expected, err := r.sign(strings.Join([]string{values.Get("OutSum"), values.Get("InvId"), r.password1}, ":"))
	if err != nil {
		return 0, err
	}
	if !signaturesEqual(expected, values.Get("SignatureValue")) {
		return 0, domain.ErrForbidden
	}

	return invoiceID, nil
}

func (r *Robokassa) sign(value string) (string, error) {
	var digest hash.Hash
	switch r.algorithm {
	case "md5":
		digest = md5.New() // #nosec G401 -- требование протокола Robokassa, не хеширование паролей.
	case "sha256":
		digest = sha256.New()
	case "sha512":
		digest = sha512.New()
	default:
		return "", fmt.Errorf("unsupported robokassa hash algorithm %q", r.algorithm)
	}

	if _, err := digest.Write([]byte(value)); err != nil {
		return "", err
	}

	return strings.ToUpper(hex.EncodeToString(digest.Sum(nil))), nil
}

func signaturesEqual(left, right string) bool {
	return subtle.ConstantTimeCompare([]byte(strings.ToUpper(left)), []byte(strings.ToUpper(right))) == 1
}

func paymentValues(values url.Values) (int64, int64, error) {
	invoiceID, err := parseInvoiceID(values.Get("InvId"))
	if err != nil {
		return 0, 0, err
	}
	amountKopecks, err := parseKopecks(values.Get("OutSum"))
	if err != nil {
		return 0, 0, err
	}

	return invoiceID, amountKopecks, nil
}

func parseInvoiceID(raw string) (int64, error) {
	invoiceID, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || invoiceID <= 0 {
		return 0, domain.FieldErrorf("InvId", "invalid", "invoice id is invalid")
	}

	return invoiceID, nil
}

func parseKopecks(raw string) (int64, error) {
	amount, ok := new(big.Rat).SetString(raw)
	if !ok || amount.Sign() < 0 {
		return 0, domain.FieldErrorf("OutSum", "invalid", "payment amount is invalid")
	}

	kopecks := new(big.Rat).Mul(amount, big.NewRat(100, 1))
	if !kopecks.IsInt() || !kopecks.Num().IsInt64() {
		return 0, domain.FieldErrorf("OutSum", "invalid", "payment amount is invalid")
	}

	return kopecks.Num().Int64(), nil
}

func formatAmount(kopecks int64) string {
	return fmt.Sprintf("%d.%02d", kopecks/100, kopecks%100)
}
