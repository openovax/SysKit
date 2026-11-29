package i18n

import (
	"reflect"
	"strings"
	"testing"
)

// walkStrings visits every string field of the struct, naming its path, so
// that a test can talk about all of them without listing them.
func walkStrings(t *testing.T, value reflect.Value, path string, visit func(path, text string)) {
	t.Helper()
	switch value.Kind() {
	case reflect.Struct:
		typ := value.Type()
		for i := 0; i < value.NumField(); i++ {
			name := typ.Field(i).Name
			walkStrings(t, value.Field(i), path+"."+name, visit)
		}
	case reflect.String:
		visit(path, value.String())
	}
}

// TestNoFieldIsBlank is the test that makes the struct-per-language choice
// worth it: a translation that forgot a field fails here rather than
// showing an empty label in the window.
func TestNoFieldIsBlank(t *testing.T) {
	for _, language := range Languages {
		text := For(language)
		walkStrings(t, reflect.ValueOf(text).Elem(), language.Name(), func(path, value string) {
			if strings.TrimSpace(value) == "" {
				t.Errorf("%s: %s is blank", language.Name(), path)
			}
		})
	}
}

// TestTranslationsCoverTheSameFields fails when one language has a field
// the other does not, which the compiler catches only for a missing
// struct field, not for a group added to one value and forgotten.
func TestTranslationsCoverTheSameFields(t *testing.T) {
	counts := make(map[string]int)
	for _, language := range Languages {
		n := 0
		walkStrings(t, reflect.ValueOf(For(language)).Elem(), "", func(string, string) { n++ })
		counts[language.Name()] = n
	}
	var first string
	for name, n := range counts {
		if first == "" {
			first = name
			continue
		}
		if n != counts[first] {
			t.Errorf("%s has %d strings, %s has %d: a translation is missing fields",
				name, n, first, counts[first])
		}
	}
}

func TestForReturnsEnglishForAnUnknownLanguage(t *testing.T) {
	if got := For(Language("de")); got != &english {
		t.Error("an unknown language did not fall back to English")
	}
	if got := For(English); got != &english {
		t.Error("English is not the English strings")
	}
	if got := For(Chinese); got != &zhHans {
		t.Error("Chinese is not the Chinese strings")
	}
}

func TestFromTagRecognisesChineseVariants(t *testing.T) {
	tests := map[string]Language{
		"zh":             Chinese,
		"zh-Hans":        Chinese,
		"zh-Hans-CN":     Chinese,
		"zh-Hant-TW":     Chinese,
		"ZH-cn":          Chinese,
		"  zh-Hans  ":    Chinese,
		"en":             English,
		"en-US":          English,
		"ja":             English,
		"":               English,
		"not-a-language": English,
	}
	for tag, want := range tests {
		if got := FromTag(tag); got != want {
			t.Errorf("FromTag(%q) = %v, want %v", tag, got, want)
		}
	}
}

func TestLanguageNamesAreInTheirOwnLanguage(t *testing.T) {
	// A language list has to be readable by someone who cannot read the
	// interface's current language yet.
	if got := Chinese.Name(); got != "中文" {
		t.Errorf("Chinese name %q, want 中文", got)
	}
	if got := English.Name(); got != "English" {
		t.Errorf("English name %q, want English", got)
	}
}

func TestTagsRoundTripThroughFromTag(t *testing.T) {
	for _, language := range Languages {
		if got := FromTag(language.Tag()); got != language {
			t.Errorf("%v tag %q came back as %v", language, language.Tag(), got)
		}
	}
}

func TestTheTwoLanguagesActuallyDiffer(t *testing.T) {
	// A copy-paste that forgot to translate a group would leave English
	// text in the Chinese table, which no blank check catches.
	differing := 0
	total := 0
	walkStrings(t, reflect.ValueOf(&english).Elem(), "", func(path, text string) {
		total++
		other := reflect.ValueOf(&zhHans).Elem()
		for _, part := range strings.Split(strings.TrimPrefix(path, "."), ".") {
			other = other.FieldByName(part)
		}
		if other.String() != text {
			differing++
		}
	})
	if total == 0 {
		t.Fatal("no strings were compared")
	}
	// Names of the app and the abbreviations of PIDs are the same on
	// purpose, so most but not all fields must differ.
	if differing < total*3/4 {
		t.Errorf("only %d of %d fields differ: the Chinese table looks untranslated",
			differing, total)
	}
}
