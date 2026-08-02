// tokenizer.go: BPE tokenizer byte-level GPT-2 style, dipakai Whisper.
//
// KENAPA CUSTOM LOADER (bukan tiktoken-go/tokenizer): dikonfirmasi via riset
// bahwa package Go tiktoken-go/tokenizer HANYA mendukung encoding bawaan
// OpenAI (cl100k_base, dst, di-compile jadi Go map statis) — TIDAK ada
// encoding "whisper" dan TIDAK ada API publik utk load vocab.json/merges.txt
// custom. Fine-tune cahya/whisper-medium-id juga berpotensi beda vocab dari
// Whisper asli, jadi bergantung ke tabel bawaan berisiko salah tanpa gejala
// jelas. Loader ini mengimplementasikan algoritma resmi (HF transformers
// tokenization_gpt2.py: bytes_to_unicode + BPE merge) dari nol.
package stt

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode"
)

// Tokenizer: BPE encoder/decoder byte-level GPT-2 style.
type Tokenizer struct {
	encoder map[string]int    // token unicode-string -> id
	decoder map[int]string    // id -> token unicode-string
	ranks   map[[2]string]int // pasangan (a,b) -> rank merge (makin kecil = makin prioritas)

	byteEncoder [256]rune     // byte -> unicode rune (bytes_to_unicode())
	byteDecoder map[rune]byte // kebalikannya

	bpeCache map[string]string // cache hasil bpe() per token unicode-string
}

// LoadTokenizer membaca vocab.json + merges.txt dari dir tokenizer.
func LoadTokenizer(dir string) (*Tokenizer, error) {
	vocabPath := dir + "/vocab.json"
	mergesPath := dir + "/merges.txt"

	vb, err := os.ReadFile(vocabPath)
	if err != nil {
		return nil, fmt.Errorf("baca %s: %w", vocabPath, err)
	}
	var encoder map[string]int
	if err := json.Unmarshal(vb, &encoder); err != nil {
		return nil, fmt.Errorf("parse %s: %w", vocabPath, err)
	}

	f, err := os.Open(mergesPath)
	if err != nil {
		return nil, fmt.Errorf("baca %s: %w", mergesPath, err)
	}
	defer f.Close()

	ranks := make(map[[2]string]int)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	lineNo := -1 // baris pertama "#version: 0.2" di-skip, jadi merge pertama rank=0
	for scanner.Scan() {
		line := scanner.Text()
		lineNo++
		if lineNo == 0 {
			continue // header "#version: ..."
		}
		if line == "" {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) != 2 {
			continue
		}
		ranks[[2]string{parts[0], parts[1]}] = lineNo - 1
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan %s: %w", mergesPath, err)
	}

	decoder := make(map[int]string, len(encoder))
	for k, v := range encoder {
		decoder[v] = k
	}

	byteEnc := bytesToUnicode()
	byteDec := make(map[rune]byte, 256)
	for b, r := range byteEnc {
		byteDec[r] = byte(b)
	}

	return &Tokenizer{
		encoder:     encoder,
		decoder:     decoder,
		ranks:       ranks,
		byteEncoder: byteEnc,
		byteDecoder: byteDec,
		bpeCache:    make(map[string]string),
	}, nil
}

// bytesToUnicode: port PERSIS dari HF transformers tokenization_gpt2.py.
// Memetakan 256 nilai byte ke 256 rune unicode yang aman-dicetak (agar byte
// mentah bisa direpresentasikan sbg string biasa sebelum BPE merge), dimulai
// dari byte "enak" (printable range: '!'..'~', '¡'..'¬', '®'..'ÿ'), sisanya
// dipetakan ke code point >=256 (chr(256+n)).
func bytesToUnicode() [256]rune {
	var bs []int
	for i := int('!'); i <= int('~'); i++ {
		bs = append(bs, i)
	}
	for i := int('¡'); i <= int('¬'); i++ {
		bs = append(bs, i)
	}
	for i := int('®'); i <= int('ÿ'); i++ {
		bs = append(bs, i)
	}
	inBS := make(map[int]bool, len(bs))
	for _, b := range bs {
		inBS[b] = true
	}
	cs := append([]int(nil), bs...)
	n := 0
	for b := 0; b < 256; b++ {
		if !inBS[b] {
			bs = append(bs, b)
			cs = append(cs, 256+n)
			n++
		}
	}
	var out [256]rune
	for i, b := range bs {
		out[b] = rune(cs[i])
	}
	return out
}

// Encode mengubah teks jadi urutan token id.
func (t *Tokenizer) Encode(text string) []int {
	var ids []int
	for _, piece := range gpt2PreSplit(text) {
		// byte-level: setiap byte UTF-8 dipetakan ke rune "aman" via byteEncoder,
		// supaya BPE merge bekerja di ranah unicode-string biasa.
		var sb strings.Builder
		for _, b := range []byte(piece) {
			sb.WriteRune(t.byteEncoder[b])
		}
		bpeStr := t.bpe(sb.String())
		for _, tok := range strings.Split(bpeStr, " ") {
			if id, ok := t.encoder[tok]; ok {
				ids = append(ids, id)
			}
			// token tak dikenal: diam-diam skip (sesuai perilaku umum
			// tokenizer HF saat vocab lengkap — seharusnya tak pernah terjadi
			// krn byte-level BPE selalu punya fallback ke unit byte tunggal).
		}
	}
	return ids
}

// Decode mengubah urutan token id jadi teks. skipSpecial: token id di atas
// vocab dasar (mis. dari added_tokens.json) diabaikan, bukan didekode sbg
// byte (dekode byte hanya berlaku utk token vocab dasar).
func (t *Tokenizer) Decode(ids []int, skipSpecial map[int]bool) string {
	var sb strings.Builder
	var byteBuf []byte
	flush := func() {
		if len(byteBuf) > 0 {
			sb.Write(byteBuf)
			byteBuf = nil
		}
	}
	for _, id := range ids {
		if skipSpecial != nil && skipSpecial[id] {
			continue
		}
		tok, ok := t.decoder[id]
		if !ok {
			continue // token id di luar vocab dasar (special token) & tidak ditandai skip — abaikan diam2
		}
		for _, r := range tok {
			if b, ok := t.byteDecoder[r]; ok {
				byteBuf = append(byteBuf, b)
			}
		}
	}
	flush()
	return sb.String()
}

// bpe menjalankan algoritma BPE merge standar (greedy, rank terendah dulu)
// pada satu "kata" (dlm ranah unicode byte-level), mengembalikan token
// hasil merge dipisah spasi. Port dari HF transformers tokenization_gpt2.py
// bpe(). Di-cache krn kata yg sama sering berulang.
func (t *Tokenizer) bpe(token string) string {
	if cached, ok := t.bpeCache[token]; ok {
		return cached
	}
	runes := []rune(token)
	word := make([]string, len(runes))
	for i, r := range runes {
		word[i] = string(r)
	}
	if len(word) <= 1 {
		t.bpeCache[token] = token
		return token
	}

	for {
		bigram, found := t.minRankPair(word)
		if !found {
			break
		}
		word = mergePair(word, bigram)
		if len(word) == 1 {
			break
		}
	}
	result := strings.Join(word, " ")
	t.bpeCache[token] = result
	return result
}

// minRankPair mencari pasangan berdampingan dgn rank merge terendah di word.
func (t *Tokenizer) minRankPair(word []string) ([2]string, bool) {
	bestRank := -1
	var best [2]string
	found := false
	for i := 0; i < len(word)-1; i++ {
		pair := [2]string{word[i], word[i+1]}
		if rank, ok := t.ranks[pair]; ok {
			if !found || rank < bestRank {
				bestRank = rank
				best = pair
				found = true
			}
		}
	}
	return best, found
}

// mergePair menggabungkan semua kemunculan pair yg berdampingan di word.
func mergePair(word []string, pair [2]string) []string {
	var out []string
	i := 0
	for i < len(word) {
		if i < len(word)-1 && word[i] == pair[0] && word[i+1] == pair[1] {
			out = append(out, pair[0]+pair[1])
			i += 2
		} else {
			out = append(out, word[i])
			i++
		}
	}
	return out
}

// --- Pre-split (pengganti regex pattern GPT-2, krn Go regexp/RE2 TIDAK
// mendukung negative lookahead (?!\S) yang dipakai pattern asli) ---
//
// Pattern asli: 's|'t|'re|'ve|'m|'ll|'d| ?\p{L}+| ?\p{N}+| ?[^\s\p{L}\p{N}]+|\s+(?!\S)|\s+
//
// Semantik whitespace-run yang direplikasi manual (diverifikasi identik
// dgn Python `regex` module via tokenizer_fixture.json, lihat tokenizer_test.go):
//   - Jika ada K spasi (rune ' ' literal) diikuti konten (huruf/angka/simbol)
//     dan K>=2: (K-1) spasi jadi token whitespace tersendiri, 1 spasi sisa
//     jadi leading-space token berikutnya.
//   - Jika K==1 diikuti konten: spasi itu MELEBUR jadi leading-space token
//     berikutnya (tidak jadi token sendiri) — sudah otomatis terjadi krn
//     content-run coba duluan dgn leading-space opsional.
//   - Jika whitespace run di UJUNG string (tak ada konten sesudahnya):
//     seluruh run jadi satu token.

var contractions = []string{"'s", "'t", "'re", "'ve", "'m", "'ll", "'d"}

func gpt2PreSplit(text string) []string {
	runes := []rune(text)
	n := len(runes)
	var out []string
	i := 0
	for i < n {
		// 1. Kontraksi (harus dicek sblm huruf, krn '\'' bukan \p{L}).
		if tok, adv, ok := matchContraction(runes, i); ok {
			out = append(out, tok)
			i += adv
			continue
		}
		// 2. Optional single leading space (literal ' ') + huruf.
		if tok, adv, ok := matchContentRun(runes, i, unicode.IsLetter); ok {
			out = append(out, tok)
			i += adv
			continue
		}
		// 3. Optional single leading space + angka.
		if tok, adv, ok := matchContentRun(runes, i, unicode.IsNumber); ok {
			out = append(out, tok)
			i += adv
			continue
		}
		// 4. Optional single leading space + simbol lain (bukan spasi/huruf/angka).
		if tok, adv, ok := matchContentRun(runes, i, isOtherSymbol); ok {
			out = append(out, tok)
			i += adv
			continue
		}
		// 5. Whitespace run.
		if runes[i] == ' ' || isWhitespaceRune(runes[i]) {
			runLen := 0
			for i+runLen < n && isWhitespaceRune(runes[i+runLen]) {
				runLen++
			}
			atEnd := i+runLen >= n
			consume := runLen
			if !atEnd && runLen >= 2 {
				consume = runLen - 1
			} else if !atEnd && runLen == 1 {
				// Semestinya tak pernah tercapai (content-run di atas sudah
				// menyerap 1 spasi + konten) — fallback aman: konsumsi 1.
				consume = 1
			}
			out = append(out, string(runes[i:i+consume]))
			i += consume
			continue
		}
		// Fallback (seharusnya tak pernah tercapai — setiap rune wajib masuk
		// salah satu kategori huruf/angka/simbol-lain/spasi): majukan 1 rune
		// drpd infinite loop diam-diam.
		out = append(out, string(runes[i]))
		i++
	}
	return out
}

func matchContraction(runes []rune, i int) (tok string, advance int, ok bool) {
	// Longest-match-first supaya "'ll" tidak salah kecocok sbg awalan "'l"
	// (kontraksi lain tidak overlap prefix, tapi urutan tetap dijaga aman).
	sorted := append([]string(nil), contractions...)
	sort.Slice(sorted, func(a, b int) bool { return len(sorted[a]) > len(sorted[b]) })
	for _, c := range sorted {
		cr := []rune(c)
		if i+len(cr) > len(runes) {
			continue
		}
		match := true
		for k, r := range cr {
			if runes[i+k] != r {
				match = false
				break
			}
		}
		if match {
			return c, len(cr), true
		}
	}
	return "", 0, false
}

// matchContentRun mereplikasi " ?<class>+": opsional SATU spasi literal,
// lalu run rune yg lolos classifier (minimal 1). Gagal (ok=false) kalau
// setelah optional-space, rune di posisi itu tidak lolos classifier.
func matchContentRun(runes []rune, i int, classifier func(rune) bool) (tok string, advance int, ok bool) {
	start := i
	j := i
	if j < len(runes) && runes[j] == ' ' {
		j++
	}
	if j >= len(runes) || !classifier(runes[j]) {
		return "", 0, false
	}
	for j < len(runes) && classifier(runes[j]) {
		j++
	}
	return string(runes[start:j]), j - start, true
}

// isOtherSymbol: rune yg BUKAN whitespace, BUKAN huruf, BUKAN angka —
// padanan [^\s\p{L}\p{N}].
func isOtherSymbol(r rune) bool {
	return !isWhitespaceRune(r) && !unicode.IsLetter(r) && !unicode.IsNumber(r)
}

func isWhitespaceRune(r rune) bool {
	return unicode.IsSpace(r)
}
