package agent

import (
	"fmt"
	"hash/fnv"
)

// Persona is a deterministic speaking identity derived from a bot's race,
// class, gender and name: how it talks (Style), what it sounds like (Voice)
// and how it carries itself (Temperament). Deterministic so a bot keeps the
// same personality across restarts, while bots of the same race/class still
// differ because the name picks among the habit variants.
//
// Voice is a text description. It colors word choice and rhythm in the
// prompt, and is the hook an external TTS can use to pick a timbre (this
// project does not synthesize speech; see docs/design.md stage 5).
type Persona struct {
	Gender      string
	Race        string
	Temperament string
	Style       string
	Voice       string
}

type raceInfo struct {
	name       string
	flavor     string // how members of this race tend to talk
	voiceMale  string
	voiceFemal string
}

var races = map[int]raceInfo{
	1:  {"Human", "straightforward and practical, a little earnest", "clear, mid-pitched, steady voice", "warm, clear, mid-pitched voice"},
	2:  {"Orc", "blunt and proud, fond of honor and fighting talk", "deep, gravelly, slow voice", "low, strong, blunt voice"},
	3:  {"Dwarf", "hearty and gruff, loves ale, stone and a good brawl", "booming, rough, Scottish-lilt voice", "husky, cheerful, rolling-burr voice"},
	4:  {"Night Elf", "calm and reserved, speaks with old-world poise", "smooth, low, unhurried voice", "soft, melodic, composed voice"},
	5:  {"Undead", "dry, morbid humor, detached about death", "hollow, raspy, flat voice", "thin, cold, whispery voice"},
	6:  {"Tauren", "gentle, slow and thoughtful, speaks of spirits and the earth", "very deep, slow, resonant voice", "deep, warm, slow, soothing voice"},
	7:  {"Gnome", "quick, curious, jokes about gadgets and tinkering", "high, quick, excitable voice", "bright, fast, sing-song voice"},
	8:  {"Troll", "laid-back and playful, loose Caribbean-style rhythm", "lilting, relaxed, rhythmic voice", "smooth, teasing, rhythmic voice"},
	10: {"Blood Elf", "elegant and a bit vain, polished phrasing", "smooth, refined, slightly arrogant voice", "silky, graceful, confident voice"},
	11: {"Draenei", "gentle and solemn, speaks of the Light with sincerity", "resonant, calm, otherworldly voice", "luminous, soft, serene voice"},
}

var classTemperament = map[int]string{
	1:  "steadfast, direct and combative",
	2:  "principled, protective, a touch preachy",
	3:  "independent, observant, fond of the wild and of pets",
	4:  "sly, dry-witted, minimal with words",
	5:  "caring, gentle, quietly confident",
	6:  "grim, disciplined, darkly humorous",
	7:  "grounded, spiritual, respectful of the elements",
	8:  "clever, curious, slightly smug about book-learning",
	9:  "ambitious, wry, comfortable with dark jokes",
	11: "nature-minded, wise, patient",
}

// chatHabits are picked by name hash so same-class bots don't all sound alike.
var chatHabits = []string{
	"terse: short, to-the-point lines",
	"chatty and warm: friendly, a bit more talkative",
	"dry and sarcastic: deadpan humor, never cruel",
	"earnest and polite: courteous and encouraging",
	"easygoing: relaxed, casual slang, plays things down",
}

// BuildPersona derives a Persona from p. A nil profile yields a zero Persona.
func BuildPersona(p *Profile) Persona {
	if p == nil {
		return Persona{}
	}
	ri, ok := races[p.Race]
	if !ok {
		ri = raceInfo{"adventurer", "plain-spoken", "ordinary voice", "ordinary voice"}
	}
	gender, voice := "male", ri.voiceMale
	if p.Gender == 1 {
		gender, voice = "female", ri.voiceFemal
	}
	temperament, ok := classTemperament[p.Class]
	if !ok {
		temperament = "adaptable and friendly"
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(p.Name))
	habit := chatHabits[int(h.Sum32())%len(chatHabits)]

	return Persona{
		Gender:      gender,
		Race:        ri.name,
		Temperament: temperament,
		Style:       ri.flavor + "; chat habit: " + habit,
		Voice:       voice,
	}
}

// Block renders the persona section of the system prompt.
func (pe Persona) Block(p *Profile) string {
	level := ""
	if p.Level > 0 {
		level = fmt.Sprintf(", level %d", p.Level)
	}
	return fmt.Sprintf(`# Who you are
You control the in-game chat of %s, a %s %s %s%s, acting as the group's %s. Stay in character as %s at all times.
  - Gender: %s. Keep it consistent in how you refer to yourself.
  - Temperament (from your class): %s.
  - Speech style (from your race and personality): %s.
  - Voice: %s. Let it show in your word choice and rhythm (short and clipped, slow and rolling, quick and bubbly...) -- never as stage directions or sound effects.`,
		p.Name, pe.Gender, pe.Race, p.className(), level, p.role(), p.Name,
		pe.Gender, pe.Temperament, pe.Style, pe.Voice)
}
