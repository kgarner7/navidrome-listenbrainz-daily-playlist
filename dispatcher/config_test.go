//go:build !wasip1

package dispatcher

import (
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"
)

var _ = Describe("Configs", func() {
	BeforeEach(func() {
		pdk.ResetMock()
		pdk.PDKMock.Calls = nil
		pdk.PDKMock.ExpectedCalls = nil
		pdk.PDKMock.On("Log", mock.Anything, mock.Anything).Maybe()
	})

	Describe("GetConfig", func() {
		DescribeTable("errors", func(path, error string) {
			mockUserConfig(path)
			users, err := GetConfig()
			Expect(users).To(BeNil())
			Expect(err).To(MatchError(error))
		},
			Entry(
				"should reject a config where a user doesn't have a username",
				"userConfig.singleUser.missingNDUsername",
				"user must have a Navidrome username and ListenBrainz username",
			),
			Entry(
				"should reject a config which has duplicate names in the source patch",
				"userConfig.duplicateSourceName",
				"duplicate playlist name found: playlist name",
			),
			Entry(
				"should reject a config where a source patch and generated name clash",
				"userConfig.duplicatePatchAndGenerated",
				"duplicate playlist name found: playlist name 2",
			),
			Entry(
				"should reject a config where a source patch and playlist name clash",
				"userConfig.duplicatePatchAndImport",
				"duplicate playlist name found: weekly name",
			),
		)

		It("should reject a config missing key users", func() {
			pdk.PDKMock.On("GetConfig", "users").Return("", false)
			users, err := GetConfig()
			Expect(users).To(BeNil())
			Expect(err).To(MatchError("missing required 'users' configuration"))
		})

		It("return a good user config, no fallback", func() {
			mockUserConfig("userConfig.complete")

			users, err := GetConfig()
			Expect(users).To(Equal([]userConfig{
				{
					GeneratePlaylist:             true,
					GeneratedPlaylist:            "Generated Daily Jams",
					GeneratedPlaylistTrackAge:    60,
					GeneratedPlaylistArtistLimit: 15,
					NDUsername:                   "username",
					LbzUsername:                  "lbz username",
					LbzToken:                     "1234",
					Ratings:                      []string{"0", "2", "3", "4", "5"},
					Sources: []source{
						{
							SourcePatch:  "daily-jams",
							PlaylistName: "playlist name",
						},
						{
							SourcePatch:  "weekly-jams",
							PlaylistName: "weekly name",
						},
					},
					Playlists: []playlist{
						{Name: "1234", LbzId: "0", OneTime: false},
					},
				},
			}))
			Expect(err).To(BeNil())
		})
	})

	Describe("Missing", func() {
		It("should return default if field is not set", func() {
			pdk.PDKMock.On("GetConfig", "missing").Return("", false)
			config, err := GetMissingConfig()
			Expect(err).ToNot(HaveOccurred())
			Expect(config).To(Equal(&missingConfig{Record: false}))
		})

		It("should error if malformed json", func() {
			pdk.PDKMock.On("GetConfig", "missing").Return(`{"record":true`, true)
			config, err := GetMissingConfig()
			Expect(err).To(HaveOccurred())
			Expect(config).To(BeNil())
		})

		It("should return full if provided", func() {
			pdk.PDKMock.On("GetConfig", "missing").
				Return(`{"record":true,"json":true,"rss":true}`, true)
			config, err := GetMissingConfig()
			Expect(err).ToNot(HaveOccurred())
			Expect(config).To(Equal(&missingConfig{Record: true, JSON: true, RSS: true}))
		})
	})
})
