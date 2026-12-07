package daemon

import (
	"context"
	"crypto/rand"
	"fmt"
	"time"

	librespot "github.com/devgianlu/go-librespot"
	"github.com/devgianlu/go-librespot/player"
	eventsenderpb "github.com/devgianlu/go-librespot/proto/spotify/event_sender"
	"google.golang.org/protobuf/proto"
)

const trackReportTimeout = 10 * time.Second

// reportTrackPlayed sends a RawCoreStream event to Spotify's gabo-receiver-service
// so that the track appears in the user's listening history on other clients.
// It is called when a track reaches its natural end (EventTypeNotPlaying).
func (p *AppPlayer) reportTrackPlayed(stream *player.Stream, msPlayed int32) {
	if stream == nil {
		return
	}
	// Only report regular tracks, not episodes (episodes use resume points).
	if stream.RequestedId.Type() != librespot.SpotifyIdTypeTrack {
		return
	}

	// Snapshot values we need from the player state before the goroutine runs.
	trackUri := stream.RequestedId.Uri()
	playbackId := make([]byte, len(stream.PlaybackId))
	copy(playbackId, stream.PlaybackId)

	contextUri := p.state.player.ContextUri
	playbackStartTime := time.Now().UnixMilli() - int64(msPlayed)
	audioFormat := audioFormatString(stream)

	// Generate a random sequence ID for the event envelope (16 bytes).
	seqID := make([]byte, 16)
	_, _ = rand.Read(seqID)

	p.goDetached(trackReportTimeout, func(ctx context.Context) {
		// Serialize the RawCoreStream message as protobuf bytes for the fragment data.
		coreStream := &eventsenderpb.RawCoreStream{
			PlaybackId:          playbackId,
			MediaType:           "audio",
			ContentUri:          trackUri,
			DisplayedContentUri: trackUri,
			ParentContentUri:    contextUri,
			PlayContext:         "context",
			SourceStart:         "context",
			ReasonStart:         "trackdone",
			SourceEnd:           "context",
			ReasonEnd:           "trackdone",
			PlaybackStartTime:   playbackStartTime,
			MsPlayed:            msPlayed,
			MsPlayedNominal:     msPlayed,
			AudioFormat:         audioFormat,
			Provider:            "spotify",
			Referrer:            "PC desktop",
			ReferrerVendor:      "computer",
			PlaybackStack:       "context-player",
		}

		coreStreamData, err := proto.Marshal(coreStream)
		if err != nil {
			p.app.log.WithError(err).WithField("uri", trackUri).
				Warn("failed marshalling RawCoreStream for listening history")
			return
		}

		req := &eventsenderpb.PublishEventsRequest{
			Event: []*eventsenderpb.EventEnvelope{
				{
					EventName:      "RawCoreStream",
					SequenceId:     seqID,
					SequenceNumber: 0,
					EventFragment: []*eventsenderpb.EventEnvelope_EventFragment{
						{
							Name: "RawCoreStream",
							Data: coreStreamData,
						},
					},
				},
			},
		}

		resp, err := p.sess.Spclient().PublishEvents(ctx, req)
		if err != nil {
			p.app.log.WithError(err).WithField("uri", trackUri).
				Warn("failed reporting track play to listening history")
			return
		}
		if len(resp.GetError()) > 0 {
			p.app.log.WithField("uri", trackUri).
				WithField("errors", fmt.Sprintf("%v", resp.GetError())).
				Warn("gabo-receiver rejected track play report")
			return
		}

		p.app.log.WithField("uri", trackUri).WithField("ms_played", msPlayed).
			Debug("reported track play to listening history")
	})
}

// audioFormatString returns a human-readable audio format string
// matching what Spotify's official client sends.
func audioFormatString(stream *player.Stream) string {
	if stream.File == nil {
		return ""
	}
	switch stream.File.GetFormat() {
	case 1, 2, 3: // OGG_VORBIS_96/160/320
		return "OGG_VORBIS"
	case 6: // FLAC
		if stream.BitDepth > 0 && stream.SampleRate > 0 {
			khz := stream.SampleRate / 1000
			sampleRateStr := formatSampleRate(khz)
			return "FLAC/FLAC-" + sampleRateStr + "/" + itoa32(stream.BitDepth)
		}
		return "FLAC"
	case 9, 10: // MP3_256/320
		return "MP3"
	default:
		return ""
	}
}

func formatSampleRate(khz int32) string {
	switch khz {
	case 44:
		return "44.1"
	case 48:
		return "48"
	case 96:
		return "96"
	default:
		return itoa32(khz)
	}
}

func itoa32(n int32) string {
	return fmt.Sprintf("%d", n)
}
