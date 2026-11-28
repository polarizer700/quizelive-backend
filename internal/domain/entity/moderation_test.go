package entity

import "testing"

func TestNormalizeStopWord(t *testing.T) {
	t.Parallel()

	word, err := NormalizeStopWord("  НаРкОтики  ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if word != "наркотики" {
		t.Fatalf("expected lowercase word, got %q", word)
	}

	word, err = NormalizeStopWord("синий  КИТ ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if word != "синий кит" {
		t.Fatalf("expected collapsed spaces, got %q", word)
	}

	if _, err = NormalizeStopWord("а"); err == nil {
		t.Fatal("expected error for too short word")
	}

	if _, err = NormalizeStopWord("123"); err == nil {
		t.Fatal("expected error for word without letters")
	}
}

func TestMatchStopWord(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		word string
		want bool
	}{
		{"exact token", "вопрос про наркотики в школе", "наркотики", true},
		{"case and yo already normalized", "синий кит бросает вызов", "синий кит", true},
		{"no partial match", "коксовый газ в металлургии", "кокс", false},
		{"phrase needs order", "кит синий плывёт", "синий кит", false},
		{"phrase window", "игра синий кит на выбывание", "синий кит", true},
		{"punctuation splits tokens", "наркотики, оружие: список", "наркотики", true},
		{"no match", "квиз про пиво", "наркотики", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := MatchStopWord(NormalizeModerationText(tt.text), tt.word)
			if got != tt.want {
				t.Fatalf("MatchStopWord(%q, %q) = %v, want %v", tt.text, tt.word, got, tt.want)
			}
		})
	}
}

func TestNormalizeModerationTextYo(t *testing.T) {
	t.Parallel()

	text := NormalizeModerationText("Ёлки-иголки")
	if !MatchStopWord(text, "елки") {
		t.Fatalf("expected ё→е normalization, got %q", text)
	}
}

func TestExcerpt(t *testing.T) {
	t.Parallel()

	long := make([]rune, 600)
	for i := range long {
		long[i] = 'а'
	}

	if got := Excerpt(string(long)); len([]rune(got)) != 500 {
		t.Fatalf("expected 500 runes, got %d", len([]rune(got)))
	}
}
