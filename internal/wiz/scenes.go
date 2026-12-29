package wiz

import (
	"cmp"
	"fmt"
	"slices"
)

// RhythmSceneID is reported while a Rhythm schedule (schdPsetId) drives the light.
const RhythmSceneID = 1000

// Scene is a lighting effect a device can run.
type Scene struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// builtInScenes comes from pywizlight's scenes.py, sorted by ID.
var builtInScenes = []Scene{
	{1, "Ocean"}, {2, "Romance"}, {3, "Sunset"}, {4, "Party"}, {5, "Fireplace"},
	{6, "Cozy"}, {7, "Forest"}, {8, "Pastel colors"}, {9, "Wake-up"}, {10, "Bedtime"},
	{11, "Warm white"}, {12, "Daylight"}, {13, "Cool white"}, {14, "Night light"}, {15, "Focus"},
	{16, "Relax"}, {17, "True colors"}, {18, "TV time"}, {19, "Plantgrowth"}, {20, "Spring"},
	{21, "Summer"}, {22, "Fall"}, {23, "Deep dive"}, {24, "Jungle"}, {25, "Mojito"},
	{26, "Club"}, {27, "Christmas"}, {28, "Halloween"}, {29, "Candlelight"}, {30, "Golden white"},
	{31, "Pulse"}, {32, "Steampunk"}, {33, "Diwali"}, {34, "White"}, {35, "Alarm"},
	{36, "Snowy sky"}, {40, "Dim-to-warm"},
}

var (
	tunableWhiteScenes  = []int{6, 9, 10, 11, 12, 13, 14, 15, 16, 18, 29, 30, 31, 32, 33, 35, 40}
	dimmableWhiteScenes = []int{9, 10, 14, 29, 31, 32, 34, 35}
	syncBoxScenes       = map[int]string{201: "Cinematic", 202: "Vibrant", 203: "Rhythmic", 204: "Relaxation"}
)

// Scenes returns every built-in scene, sorted by name.
func Scenes() []Scene {
	return slices.SortedFunc(slices.Values(builtInScenes), func(a, b Scene) int { return cmp.Compare(a.Name, b.Name) })
}

// Scenes returns the scenes a device can be switched to, sorted by name.
func (c Capabilities) Scenes() []Scene {
	if !c.Effects {
		return nil
	}
	switch c.Class {
	case RGB:
		return Scenes()
	case TunableWhite:
		return scenesWithIDs(tunableWhiteScenes)
	case DimmableWhite:
		return scenesWithIDs(dimmableWhiteScenes)
	}
	return nil
}

func scenesWithIDs(ids []int) []Scene {
	return slices.DeleteFunc(Scenes(), func(s Scene) bool { return !slices.Contains(ids, s.ID) })
}

// SceneName names any scene ID a device may report, including Rhythm, custom modes made in
// the WiZ app and sync-box scenes, none of which can be set from here.
func SceneName(id int) string {
	if i := slices.IndexFunc(builtInScenes, func(s Scene) bool { return s.ID == id }); i >= 0 {
		return builtInScenes[i].Name
	}
	if name, ok := syncBoxScenes[id]; ok {
		return name
	}
	switch {
	case id == RhythmSceneID:
		return "Rhythm"
	case id >= 256 && id <= 265:
		return fmt.Sprintf("Custom Mode %d", id-255)
	}
	return fmt.Sprintf("Scene %d", id)
}
