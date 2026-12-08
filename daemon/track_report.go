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

func (p *AppPlayer) reportTrackPlayed(stream *player.Stream, msPlayed int32) {
	if stream == nil {
		return
	}
	if stream.RequestedId.Type() != librespot.SpotifyIdTypeTrack {
		return
	}
	trackUri := stream.RequestedId.Uri()
	playbackId := make([]byte, len(stream.PlaybackId))
	copy(playbackId, stream.PlaybackId)
	contextUri := p.state.player.ContextUri
	playbackStartTime := time.Now().UnixMilli() - int64(msPlayed)
	audioFormat := audioFormatString(stream)
	seqID := make([]byte, 16)
	_, _ = rand.Read(seqID)

	p.goDetached(trackReportTimeout, func(ctx context.Context) {
		mediaType := "audio"
		playContext := "context"
		sourceStart := "context"
		reasonStart := "trackdone"
		sourceEnd := "context"
		reasonEnd := "trackdone"
		provider := "spotify"
		referrer := "PC desktop"
		referrerVendor := "computer"
		playbackStack := "context-player"

		coreStream := &eventsenderpb.RawCoreStream{
			PlaybackId:          playbackId,
			MediaType:           &mediaType,
			ContentUri:          &trackUri,
			DisplayedContentUri: &trackUri,
			ParentContentUri:    &contextUri,
			PlayContext:         &playContext,
			SourceStart:         &sourceStart,
			ReasonStart:         &reasonStart,
			SourceEnd:           &sourceEnd,
			ReasonEnd:           &reasonEnd,
			PlaybackStartTime:   &playbackStartTime,
			MsPlayed:            &msPlayed,
			MsPlayedNominal:     &msPlayed,
			AudioFormat:         &audioFormat,
			Provider:            &provider,
			Referrer:            &referrer,
			ReferrerVendor:      &referrerVendor,
			PlaybackStack:       &playbackStack,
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
					EventName:      proto.String("RawCoreStream"),
					SequenceId:     seqID,
					SequenceNumber: proto.Int32(0),
					EventFragment: []*eventsenderpb.EventEnvelope_EventFragment{
						{Name: proto.String("RawCoreStream"), Data: coreStreamData},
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

func audioFormatString(stream *player.Stream) string {
	if stream.File == nil {
		return ""
	}
	switch stream.File.GetFormat() {
	case 1, 2, 3:
		return "OGG_VORBIS"
	case 6:
		if stream.BitDepth > 0 && stream.SampleRate > 0 {
			return "FLAC/FLAC-" + formatSampleRate(stream.SampleRate/1000) + "/" + itoa32(stream.BitDepth)
		}
		return "FLAC"
	case 9, 10:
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

func itoa32(n int32) string { return fmt.Sprintf("%d", n) }
