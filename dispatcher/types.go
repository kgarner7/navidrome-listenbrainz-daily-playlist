package dispatcher

type JobType string

const (
	FetchPatches   JobType = "fetch-patches"
	GenerateJams   JobType = "generate-jams"
	ImportPlaylist JobType = "import-playlist"
	ProcessMissing JobType = "process-missing"
)

type generationJob struct {
	Name        string `json:"name"`
	TrackAge    int    `json:"trackAge"`
	ArtistLimit int    `json:"artistLimit"`
}

type importJob struct {
	Name  string `json:"name"`
	LbzId string `json:"lbzId"`
}

type source struct {
	SourcePatch  string `json:"sourcePatch"`
	PlaylistName string `json:"playlistName"`
}

type patchJob struct {
	Sources []source `json:"sources"`
}

type Job struct {
	JobType       JobType        `json:"jobType"`
	Username      string         `json:"username"`
	LbzUsername   string         `json:"lbzUsername"`
	LbzToken      string         `json:"lbzToken"`
	Ratings       map[int32]bool `json:"ratings"`
	RecordMissing bool           `json:"recordMissing"`

	Generate *generationJob `json:"generate,omitempty"`
	Import   *importJob     `json:"import,omitempty"`
	Patch    *patchJob      `json:"patch,omitempty"`
}

type playlist struct {
	Name    string `json:"name"`
	LbzId   string `json:"lbzId"`
	OneTime bool   `json:"oneTime"`
}

type userConfig struct {
	GeneratePlaylist             bool       `json:"generatePlaylist"`
	GeneratedPlaylist            string     `json:"generatedPlaylist"`
	GeneratedPlaylistTrackAge    int        `json:"generatedPlaylistTrackAge"`
	GeneratedPlaylistArtistLimit int        `json:"generatedPlaylistArtistLimit"`
	NDUsername                   string     `json:"username"`
	LbzUsername                  string     `json:"lbzUsername"`
	LbzToken                     string     `json:"lbzToken"`
	Ratings                      []string   `json:"ratings,omitempty"`
	Sources                      []source   `json:"sources"`
	Playlists                    []playlist `json:"playlists"`
}

type artist struct {
	MBID string `json:"mbid"`
	Name string `json:"name"`
}

type CollapsedRecording struct {
	Album     string         `json:"album"`
	AlbumMbid string         `json:"albumMbid"`
	Artist    string         `json:"artist"`
	Artists   []artist       `json:"artists"`
	FirstDate string         `json:"date"`
	ISRSs     []string       `json:"isrcs,omitempty"`
	Length    uint32         `json:"len"`
	MBID      string         `json:"mbid"`
	Name      string         `json:"name"`
	URLS      []collapsedUrl `json:"urls,omitempty"`
}

type collapsedUrl struct {
	Types []string `json:"types"`
	URL   string   `json:"url"`
}

type missingConfig struct {
	Record bool `json:"record"`
	JSON   bool `json:"json"`
	RSS    bool `json:"rss"`
}
