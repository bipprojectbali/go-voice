package normalize

import "sort"

// sortedKeys mengembalikan key map terurut terpanjang-dulu (lalu alfabet) agar
// pencocokan deterministik & akronim panjang tidak kalah oleh yang pendek.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortSliceLongestFirst(keys)
	return keys
}

// sortSliceLongestFirst mengurutkan in-place: terpanjang dulu, lalu alfabet.
func sortSliceLongestFirst(keys []string) {
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
}
