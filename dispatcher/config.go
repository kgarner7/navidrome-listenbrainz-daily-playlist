package dispatcher

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
)

func GetConfig() ([]userConfig, error) {
	users, ok := pdk.GetConfig("users")
	if !ok {
		return nil, errors.New("missing required 'users' configuration")
	}

	userMapping := []userConfig{}
	err := json.Unmarshal([]byte(users), &userMapping)
	if err != nil {
		return nil, fmt.Errorf("invalid user mapping: %s. Should be a mapping of Navidrome users to ListenBrainz usernames", users)
	}

	for _, user := range userMapping {
		names := map[string]bool{}

		if user.NDUsername == "" || user.LbzUsername == "" {
			return nil, errors.New("user must have a Navidrome username and ListenBrainz username")
		}

		if len(user.Sources) > 0 {
			for _, source := range user.Sources {
				_, existing := names[source.PlaylistName]
				if existing {
					return nil, fmt.Errorf("duplicate playlist name found: %s", source.PlaylistName)
				}

				names[source.PlaylistName] = true
			}
		}

		if user.GeneratePlaylist && user.GeneratedPlaylist != "" {
			_, existing := names[user.GeneratedPlaylist]
			if existing {
				return nil, fmt.Errorf("duplicate playlist name found: %s", user.GeneratedPlaylist)
			}

			names[user.GeneratedPlaylist] = true
		}

		if len(user.Playlists) > 0 {
			for _, playlist := range user.Playlists {
				_, existing := names[playlist.Name]
				if existing {
					return nil, fmt.Errorf("duplicate playlist name found: %s", playlist.Name)
				}
				names[playlist.Name] = true
			}
		}
	}

	return userMapping, nil
}

func GetMissingConfig() (*missingConfig, error) {
	missing, ok := pdk.GetConfig("missing")
	if !ok {
		return &missingConfig{Record: false}, nil
	}

	var config missingConfig
	err := json.Unmarshal([]byte(missing), &config)

	if err != nil {
		return nil, err
	}

	return &config, err
}
