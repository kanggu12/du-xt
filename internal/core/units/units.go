// Package units reads sizes as people type them and writes them out, the way du
// does: K, M and G are powers of 1024, and KB, MB and GB powers of 1000.
package units

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// letters are the unit letters in order: K is one step of 1024 or 1000, M two.
const letters = "KMGTPE"

// Show formats a size for the table: "512", "8.3G", "471G". It has one decimal
// below 100, so that the rows of a table can be told apart.
func Show(n int64) string {
	if n < 1024 {
		return strconv.FormatInt(n, 10)
	}
	v, unit := float64(n), -1
	// A value that would print as 1000 or more moves to the next unit, so a
	// size never has four digits: "1.0G" and not "1021M".
	for v >= 999.5 && unit < len(letters)-1 {
		v /= 1024
		unit++
	}
	// 99.95 rounds to 100 at one decimal.
	if v >= 99.95 {
		return fmt.Sprintf("%.0f%c", v, letters[unit])
	}
	return fmt.Sprintf("%.1f%c", v, letters[unit])
}

// Human formats a size exactly as du -h does (base 1024) or du --si (base
// 1000): rounded up, with one decimal below 10. "4.0K", "13G".
func Human(n, base int64) string {
	if n < base {
		return strconv.FormatInt(n, 10)
	}
	// Integers only: a float can round a size just above a whole number down
	// to it, and du rounds it up.
	whole, div, unit := n, int64(1), -1
	for whole >= base && unit < len(letters)-1 {
		div *= base
		whole = n / div
		unit++
	}
	rest := n % div
	if whole < 10 {
		// Ten times the largest unit, an exabyte, fits in 64 bits without a
		// sign.
		tenths := (uint64(rest)*10 + uint64(div) - 1) / uint64(div)
		if tenths == 10 {
			whole, tenths = whole+1, 0
		}
		if whole < 10 {
			return fmt.Sprintf("%d.%d%s", whole, tenths, letter(unit, base))
		}
		return fmt.Sprintf("%d%s", whole, letter(unit, base))
	}
	if rest > 0 {
		whole++
	}
	// Rounding up can reach the next unit: 1023.5K is 1.0M.
	if whole == base && unit < len(letters)-1 {
		return "1.0" + letter(unit+1, base)
	}
	return fmt.Sprintf("%d%s", whole, letter(unit, base))
}

// letter is a unit as du writes it: the decimal kilo is a small k.
func letter(unit int, base int64) string {
	if unit == 0 && base == 1000 {
		return "k"
	}
	return letters[unit : unit+1]
}

// Blocks is a size in blocks of the given size, rounded up as du does.
func Blocks(n, size int64) int64 {
	b := n / size
	if n%size > 0 {
		b++
	}
	return b
}

// What is wrong with a text that should be a size.
var (
	ErrSize  = errors.New("not a size: use a number like 4096, 500M or 1.5T")
	ErrLarge = errors.New("a size too large for a number")
)

// Parse reads a size: "1048576", "100K", "1.5T", "20GB", "20GiB". A letter alone
// is a power of 1024, as in du -B; with a B behind it, a power of 1000.
func Parse(s string) (int64, error) {
	// A + says nothing, and du takes it.
	s = strings.TrimPrefix(s, "+")
	digits := strings.TrimRight(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
	if digits == "" || strings.Trim(digits, "0123456789.") != "" {
		return 0, ErrSize
	}
	unit, ok := factor(s[len(digits):])
	// du has units past those that a number holds.
	if u := strings.ToUpper(s[len(digits):]); u != "" && strings.ContainsRune("ZYRQ", rune(u[0])) {
		return 0, ErrLarge
	}
	if !ok {
		return 0, ErrSize
	}
	// Whole numbers stay whole: a float would lose the last digits of a large
	// one.
	if n, err := strconv.ParseInt(digits, 10, 64); err == nil {
		if n > math.MaxInt64/unit {
			return 0, ErrLarge
		}
		return n * unit, nil
	}
	f, err := strconv.ParseFloat(digits, 64)
	if err != nil {
		return 0, ErrSize
	}
	if f *= float64(unit); f >= math.MaxInt64 {
		return 0, ErrLarge
	}
	return int64(f), nil
}

// factor is what a unit stands for: "", "B", "K", "KB", "KiB", in any case.
func factor(unit string) (int64, bool) {
	u := strings.ToUpper(unit)
	if u == "" || u == "B" {
		return 1, true
	}
	power := strings.IndexByte(letters, u[0]) + 1
	base := int64(1024)
	switch u[1:] {
	case "", "IB":
	case "B":
		base = 1000
	default:
		return 0, false
	}
	if power == 0 {
		return 0, false
	}
	n := int64(1)
	for range power {
		n *= base
	}
	return n, true
}

// Block is how du -B writes sizes: in blocks of Size, with Unit after each
// number when the option named only a unit.
type Block struct {
	Size int64
	Unit string
}

// ParseBlock reads the value of -B: "4096", "1M", or a unit alone as in -BM,
// which du repeats after every number.
func ParseBlock(s string) (Block, error) {
	if f, ok := factor(s); ok && s != "" {
		return Block{Size: f, Unit: spelled(s)}, nil
	}
	n, err := Parse(s)
	if err == nil && n == 0 {
		err = ErrSize
	}
	if err != nil {
		return Block{}, err
	}
	return Block{Size: n}, nil
}

// spelled is a unit as du repeats it: "kB", "M", "MiB".
func spelled(unit string) string {
	u := strings.ToUpper(unit)
	if u == "B" {
		return ""
	}
	if u == "KB" {
		return "kB"
	}
	return strings.Replace(u, "IB", "iB", 1)
}

// Format writes a size in these blocks.
func (b Block) Format(n int64) string {
	return strconv.FormatInt(Blocks(n, b.Size), 10) + b.Unit
}
