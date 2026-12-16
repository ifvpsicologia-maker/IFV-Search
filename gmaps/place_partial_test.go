package gmaps_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/gosom/google-maps-scraper/gmaps"
	"github.com/gosom/scrapemate"
	"github.com/stretchr/testify/require"
)

func TestPlaceJobKeepsTheListNameWhenThePageFails(t *testing.T) {
	t.Parallel()

	job := gmaps.NewPlaceJob("input-1", "pt", "https://www.google.com/maps/place/../data=!4m7", false, false)
	job.ListTitle = "Colégio AZ Goiânia"

	result, next, err := job.Process(context.Background(), &scrapemate.Response{
		Error: errors.New("timeout while getting raw data"),
	})

	require.NoError(t, err)
	require.Empty(t, next)
	entry, ok := result.(*gmaps.Entry)
	require.True(t, ok)
	require.Equal(t, "Colégio AZ Goiânia", entry.Title)
	require.Equal(t, job.GetURL(), entry.Link)
	require.Equal(t, "input-1", entry.ID)
}

func TestPlaceJobKeepsTheNameWrittenInTheAddressWhenThePageFails(t *testing.T) {
	t.Parallel()

	job := gmaps.NewPlaceJob(
		"input-1",
		"pt",
		"https://www.google.com/maps/place/Col%C3%A9gio+Estadual+Damiana/data=!4m7",
		false,
		false,
	)

	result, _, err := job.Process(context.Background(), &scrapemate.Response{
		Error: errors.New("unexpected page type"),
	})

	require.NoError(t, err)
	entry, ok := result.(*gmaps.Entry)
	require.True(t, ok)
	require.Equal(t, "Colégio Estadual Damiana", entry.Title)
}

func TestGmapJobPassesTheListNameToThePlace(t *testing.T) {
	t.Parallel()

	job := gmaps.NewGmapJob("input-1", "pt", "colégio", 1, false, "", 0)
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(`
		<html><body>
			<div role="feed">
				<div jsaction="x"><a href="https://www.google.com/maps/place/../data=!4m7" aria-label="Colégio AZ Goiânia"></a></div>
			</div>
		</body></html>
	`))
	require.NoError(t, err)

	_, next, err := job.Process(context.Background(), &scrapemate.Response{Document: doc})

	require.NoError(t, err)
	require.Len(t, next, 1)
	place, ok := next[0].(*gmaps.PlaceJob)
	require.True(t, ok)
	require.Equal(t, "Colégio AZ Goiânia", place.ListTitle)
}
