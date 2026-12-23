// Package numutil 提供与 Python 语义一致的数值工具。
package numutil

import (
	"math"
	"math/big"
	"strconv"
)

// Round 复刻 Python 的 round(float, ndigits)。
//
// Python 对浮点数的**精确值**做十进制舍入，且采用「四舍六入五成双」
// （half-even）。常见写法 math.RoundToEven(v*10^n)/10^n 会先做一次乘法，
// 引入额外误差，在 12.345、2.675 这类值上与 Python 不一致。
// 这里用 big.Rat 精确保留二进制值再舍入。
func Round(v float64, digits int) float64 {
	if v == 0 {
		return v
	}
	neg := v < 0
	if neg {
		v = -v
	}

	r := new(big.Rat).SetFloat64(v)
	pow := pow10(digits)
	r.Mul(r, new(big.Rat).SetInt(pow))

	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(r.Num(), r.Denom(), rem)

	// 余数与分母比较，决定进位；正好一半时向偶数取整。
	twice := new(big.Int).Lsh(rem, 1)
	switch cmp := twice.Cmp(r.Denom()); {
	case cmp > 0 || (cmp == 0 && q.Bit(0) == 1):
		q.Add(q, big.NewInt(1))
	}

	out := new(big.Rat).SetInt(q)
	out.Quo(out, new(big.Rat).SetInt(pow))
	f, _ := out.Float64()
	if neg {
		return -f
	}
	return f
}

func pow10(n int) *big.Int {
	if n <= 0 {
		return big.NewInt(1)
	}
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

// PyFloat 复刻 Python 的 str(float)：整数浮点保留一位小数（-5.0）。
func PyFloat(v float64) string {
	if math.IsNaN(v) {
		return "nan"
	}
	if math.IsInf(v, 1) {
		return "inf"
	}
	if math.IsInf(v, -1) {
		return "-inf"
	}
	if v == math.Trunc(v) {
		return strconv.FormatFloat(v, 'f', 1, 64)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}
