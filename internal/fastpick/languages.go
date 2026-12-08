package fastpick

import (
	"regexp"
	"strings"
)

// Language: how add-ons hint at an audio language in titles (flags, words) and how files tag their audio tracks.
type Language struct {
	Code  string
	Name  string
	Short string
	Flags []string
	Tags  []string
	Words *regexp.Regexp
}

// Languages, in the order the Configure page lists them.
var Languages = []Language{
	{"pt", "Português", "PT", []string{"🇵🇹", "🇧🇷"}, []string{"por", "pt", "pob", "pt-br"}, regexp.MustCompile(`(?i)\b(dublad[oa]s?|dublagem|pt[-. ]?br|portugu[eê]s|portuguese|brazilian)\b`)},
	{"en", "English", "EN", []string{"🇬🇧", "🇺🇸"}, []string{"eng", "en"}, regexp.MustCompile(`(?i)\b(english|dual[ .-]?audio|multi)\b`)},
	{"es", "Español", "ES", []string{"🇪🇸", "🇲🇽"}, []string{"spa", "es", "es-419"}, regexp.MustCompile(`(?i)\b(latino|castellano|spanish|español|espanol)\b`)},
	{"fr", "Français", "FR", []string{"🇫🇷"}, []string{"fre", "fra", "fr"}, regexp.MustCompile(`(?i)\b(french|truefrench|vff|vf2?)\b`)},
	{"de", "Deutsch", "DE", []string{"🇩🇪"}, []string{"ger", "deu", "de"}, regexp.MustCompile(`(?i)\b(german|deutsch)\b`)},
	{"it", "Italiano", "IT", []string{"🇮🇹"}, []string{"ita", "it"}, regexp.MustCompile(`(?i)\b(italian|italiano)\b`)},
	{"ja", "日本語", "JA", []string{"🇯🇵"}, []string{"jpn", "ja"}, regexp.MustCompile(`(?i)\bjapanese\b`)},
	{"ru", "Русский", "RU", []string{"🇷🇺"}, []string{"rus", "ru"}, regexp.MustCompile(`(?i)\b(russian|rus)\b`)},
}

func LanguageByCode(code string) *Language {
	for i := range Languages {
		if Languages[i].Code == code {
			return &Languages[i]
		}
	}
	return nil
}

var (
	anyFlag = regexp.MustCompile(`[\x{1F1E6}-\x{1F1FF}]{2}`)
	// "Legendado" (Portuguese subtitles) with no dub: the 🇧🇷 flag is about the subtitles, the audio is the original.
	subtitledOnly = regexp.MustCompile(`(?i)\blegendad[oa]s?\b`)
	dubbedPT      = regexp.MustCompile(`(?i)\b(dublad[oa]s?|dublagem|dual[ .-]?audio|nacional)\b`)
)

// TitleLanguages: the languages a title hints at. Titles with no flag and no language word are usually English-only,
// and so is the original audio of a Portuguese-subtitled release.
func TitleLanguages(title string) map[string]bool {
	found := map[string]bool{}
	for _, l := range Languages {
		hit := l.Words.MatchString(title)
		for _, f := range l.Flags {
			hit = hit || strings.Contains(title, f)
		}
		if hit {
			found[l.Code] = true
		}
	}
	if subtitledOnly.MatchString(title) && !dubbedPT.MatchString(title) {
		delete(found, "pt")
		found["en"] = true
	}
	if !anyFlag.MatchString(title) && len(found) == 0 {
		found["en"] = true
	}
	return found
}

// AudioTrack is an audio track as Stremio's ffprobe reports it, e.g. {Language: "por", Title: "Dublado"}.
type AudioTrack struct {
	Language string `json:"language"`
	Title    string `json:"title"`
}

// TrackLanguages: the languages of a file's audio tracks. A track without a language tag counts only if its title
// names the language.
func TrackLanguages(tracks []AudioTrack) map[string]bool {
	found := map[string]bool{}
	for _, t := range tracks {
		tag := strings.ToLower(t.Language)
		for _, l := range Languages {
			for _, lt := range l.Tags {
				if lt == tag {
					found[l.Code] = true
				}
			}
			if t.Title != "" && l.Words.MatchString(t.Title) {
				found[l.Code] = true
			}
		}
	}
	return found
}
