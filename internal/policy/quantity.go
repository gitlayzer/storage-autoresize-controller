package policy

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// Bound both parsing work and powers before allocating arbitrary-precision values.
const maxQuantityLength = 256
const maxQuantityExponent = 256

var quantityParts = regexp.MustCompile(`^([+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+))(.*)$`)

// Bytes validates the original quantity exactly, before Kubernetes can round
// fractional bytes or saturate binary quantities. Manager and controller share
// this contract: at most 256 bytes, decimal exponent within [-256, 256], and a
// positive integral byte count no larger than MaxInt64.
func Bytes(raw string) (int64, error) {
	if len(raw) == 0 || len(raw) > maxQuantityLength {
		return 0, fmt.Errorf("storage quantity must contain 1 to %d bytes", maxQuantityLength)
	}
	parts := quantityParts.FindStringSubmatch(raw)
	if parts == nil {
		return 0, fmt.Errorf("invalid storage quantity")
	}
	suffix := parts[2]
	base, exponent := int64(10), int64(0)
	switch suffix {
	case "":
	case "n":
		exponent = -9
	case "u":
		exponent = -6
	case "m":
		exponent = -3
	case "k", "M", "G", "T", "P", "E":
		exponent = int64(strings.Index("kMGTPE", suffix)+1) * 3
	case "Ki", "Mi", "Gi", "Ti", "Pi", "Ei":
		base = 2
		exponent = int64(strings.Index("KMGTPE", suffix[:1])+1) * 10
	default:
		if len(suffix) < 2 || (suffix[0] != 'e' && suffix[0] != 'E') {
			return 0, fmt.Errorf("invalid storage quantity suffix")
		}
		var err error
		exponent, err = strconv.ParseInt(suffix[1:], 10, 32)
		if err != nil || exponent < -maxQuantityExponent || exponent > maxQuantityExponent {
			return 0, fmt.Errorf("storage quantity exponent out of range")
		}
	}
	value, ok := new(big.Rat).SetString(parts[1])
	if !ok {
		return 0, fmt.Errorf("invalid storage quantity")
	}
	factor := new(big.Int).Exp(big.NewInt(base), big.NewInt(absExponent(exponent)), nil)
	if exponent < 0 {
		value.Quo(value, new(big.Rat).SetInt(factor))
	} else {
		value.Mul(value, new(big.Rat).SetInt(factor))
	}
	if !value.IsInt() {
		return 0, fmt.Errorf("fractional storage byte")
	}
	if value.Sign() <= 0 || !value.Num().IsInt64() {
		return 0, fmt.Errorf("storage quantity must be a positive int64")
	}
	return value.Num().Int64(), nil
}

func absExponent(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
