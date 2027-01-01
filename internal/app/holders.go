package app

import "strconv"

// HoldersLabel это подпись о программах, держащих VPN: одна по названию, больше числом.
func HoldersLabel(programs []string) string {
	switch n := len(programs); n {
	case 0:
		return ""
	case 1:
		return programs[0]
	default:
		word := "программ"
		if d, h := n%10, n%100; d == 1 && h != 11 {
			word = "программа"
		} else if d >= 2 && d <= 4 && (h < 12 || h > 14) {
			word = "программы"
		}
		return strconv.Itoa(n) + " " + word
	}
}
