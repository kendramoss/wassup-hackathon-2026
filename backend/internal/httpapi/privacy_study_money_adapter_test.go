package httpapi

import (
	"math/big"
	"regexp"
	"strings"
)

var studyCostDecimal = regexp.MustCompile(`^[+-]?[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]{1,3})?$`)

func studyReportedCostNanos(text string) (int64, error) {
	text = strings.TrimSpace(text)
	if len(text) > 128 || !studyCostDecimal.MatchString(text) {
		return 0, errStudyGateway
	}
	value, ok := new(big.Rat).SetString(text)
	if !ok || value.Sign() < 0 {
		return 0, errStudyGateway
	}
	value.Mul(value, big.NewRat(1_000_000_000, 1))
	whole, remainder := new(big.Int), new(big.Int)
	whole.QuoRem(value.Num(), value.Denom(), remainder)
	if remainder.Sign() > 0 {
		whole.Add(whole, big.NewInt(1))
	}
	if !whole.IsInt64() || whole.Sign() < 0 {
		return 0, errStudyGateway
	}
	return whole.Int64(), nil
}
