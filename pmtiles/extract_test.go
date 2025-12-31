package pmtiles

import (
	"bytes"
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"

	"github.com/RoaringBitmap/roaring/roaring64"
	"github.com/stretchr/testify/assert"
)

func TestRelevantEntries(t *testing.T) {
	entries := make([]EntryV3, 0)
	entries = append(entries, EntryV3{0, 0, 0, 1})

	bitmap := roaring64.New()
	bitmap.Add(0)

	tiles, leaves := RelevantEntries(bitmap, 4, entries)

	assert.Equal(t, len(tiles), 1)
	assert.Equal(t, len(leaves), 0)
}

func TestRelevantEntriesRunLength(t *testing.T) {
	entries := make([]EntryV3, 0)
	entries = append(entries, EntryV3{0, 0, 0, 5})

	bitmap := roaring64.New()
	bitmap.Add(1)
	bitmap.Add(2)
	bitmap.Add(4)

	tiles, leaves := RelevantEntries(bitmap, 4, entries)

	assert.Equal(t, len(tiles), 2)
	assert.Equal(t, tiles[0].RunLength, uint32(2))
	assert.Equal(t, tiles[1].RunLength, uint32(1))
	assert.Equal(t, len(leaves), 0)
}

func TestRelevantEntriesLeaf(t *testing.T) {
	entries := make([]EntryV3, 0)
	entries = append(entries, EntryV3{0, 0, 0, 0})

	bitmap := roaring64.New()
	bitmap.Add(1)

	tiles, leaves := RelevantEntries(bitmap, 4, entries)

	assert.Equal(t, len(tiles), 0)
	assert.Equal(t, len(leaves), 1)
}

func TestRelevantEntriesNotLeaf(t *testing.T) {
	entries := make([]EntryV3, 0)
	entries = append(entries, EntryV3{0, 0, 0, 0})
	entries = append(entries, EntryV3{2, 0, 0, 1})
	entries = append(entries, EntryV3{4, 0, 0, 0})

	bitmap := roaring64.New()
	bitmap.Add(3)

	tiles, leaves := RelevantEntries(bitmap, 4, entries)

	assert.Equal(t, len(tiles), 0)
	assert.Equal(t, len(leaves), 0)
}

func TestRelevantEntriesMaxZoom(t *testing.T) {
	entries := make([]EntryV3, 0)
	entries = append(entries, EntryV3{0, 0, 0, 0})

	bitmap := roaring64.New()
	bitmap.Add(6)
	_, leaves := RelevantEntries(bitmap, 1, entries)
	assert.Equal(t, len(leaves), 0)

	_, leaves = RelevantEntries(bitmap, 2, entries)
	assert.Equal(t, len(leaves), 1)
}

func TestReencodeEntries(t *testing.T) {
	entries := make([]EntryV3, 0)
	entries = append(entries, EntryV3{0, 400, 10, 1})
	entries = append(entries, EntryV3{1, 500, 20, 2})

	reencoded, result, datalen, addressed, contents := reencodeEntries(entries)

	assert.Equal(t, 2, len(result))
	assert.Equal(t, result[0].SrcOffset, uint64(400))
	assert.Equal(t, result[0].Length, uint64(10))
	assert.Equal(t, result[1].SrcOffset, uint64(500))
	assert.Equal(t, result[1].Length, uint64(20))

	assert.Equal(t, 2, len(reencoded))
	assert.Equal(t, reencoded[0].Offset, uint64(0))
	assert.Equal(t, reencoded[1].Offset, uint64(10))

	assert.Equal(t, uint64(30), datalen)
	assert.Equal(t, uint64(3), addressed)
	assert.Equal(t, uint64(2), contents)
}

func TestReencodeEntriesDuplicate(t *testing.T) {
	entries := make([]EntryV3, 0)
	entries = append(entries, EntryV3{0, 400, 10, 1})
	entries = append(entries, EntryV3{1, 500, 20, 1})
	entries = append(entries, EntryV3{2, 400, 10, 1})

	reencoded, result, datalen, addressed, contents := reencodeEntries(entries)

	assert.Equal(t, 2, len(result))
	assert.Equal(t, result[0].SrcOffset, uint64(400))
	assert.Equal(t, result[0].Length, uint64(10))
	assert.Equal(t, result[1].SrcOffset, uint64(500))
	assert.Equal(t, result[1].Length, uint64(20))

	assert.Equal(t, len(reencoded), 3)
	assert.Equal(t, reencoded[0].Offset, uint64(0))
	assert.Equal(t, reencoded[1].Offset, uint64(10))
	assert.Equal(t, reencoded[2].Offset, uint64(0))

	assert.Equal(t, uint64(30), datalen)
	assert.Equal(t, uint64(3), addressed)
	assert.Equal(t, uint64(2), contents)
}

func TestReencodeContiguous(t *testing.T) {
	entries := make([]EntryV3, 0)
	entries = append(entries, EntryV3{0, 400, 10, 0})
	entries = append(entries, EntryV3{1, 410, 20, 0})

	_, result, _, _, _ := reencodeEntries(entries)

	assert.Equal(t, len(result), 1)
	assert.Equal(t, result[0].SrcOffset, uint64(400))
	assert.Equal(t, result[0].Length, uint64(30))
}

func TestMergeRanges(t *testing.T) {
	ranges := make([]srcDstRange, 0)
	ranges = append(ranges, srcDstRange{0, 0, 50})
	ranges = append(ranges, srcDstRange{60, 60, 60})

	result, totalTransferBytes := mergeRanges(ranges, 0.1)

	assert.Equal(t, 1, result.Len())
	assert.Equal(t, uint64(120), totalTransferBytes)
	front := result.Front().Value.(overfetchRange)
	assert.Equal(t, srcDstRange{0, 0, 120}, front.Rng)
	assert.Equal(t, 2, len(front.CopyDiscards))
	assert.Equal(t, copyDiscard{50, 10}, front.CopyDiscards[0])
	assert.Equal(t, copyDiscard{60, 0}, front.CopyDiscards[1])
}

func TestMergeRangesMultiple(t *testing.T) {
	ranges := make([]srcDstRange, 0)
	ranges = append(ranges, srcDstRange{0, 0, 50})
	ranges = append(ranges, srcDstRange{60, 60, 10})
	ranges = append(ranges, srcDstRange{80, 80, 10})

	result, totalTransferBytes := mergeRanges(ranges, 0.3)
	front := result.Front().Value.(overfetchRange)
	assert.Equal(t, uint64(90), totalTransferBytes)
	assert.Equal(t, 1, result.Len())
	assert.Equal(t, srcDstRange{0, 0, 90}, front.Rng)
	assert.Equal(t, 3, len(front.CopyDiscards))
}

func TestMergeRangesNonSrcOrdered(t *testing.T) {
	ranges := make([]srcDstRange, 0)
	ranges = append(ranges, srcDstRange{20, 0, 50})
	ranges = append(ranges, srcDstRange{0, 60, 50})

	result, _ := mergeRanges(ranges, 0.1)
	assert.Equal(t, 2, result.Len())
}

func TestExtractToWriterSimple(t *testing.T) {
	// Create a simple mock archive with tiles at various zoom levels
	header := HeaderV3{
		TileType: Mvt,
		Clustered: true,
	}
	tiles := map[Zxy][]byte{
		{0, 0, 0}: {0, 1, 2, 3},
		{1, 0, 0}: {1, 2, 3, 4},
		{1, 1, 0}: {2, 3, 4, 5},
		{2, 0, 0}: {3, 4, 5, 6},
		{2, 1, 1}: {4, 5, 6, 7},
	}

	mockBucket := mockBucket{make(map[string][]byte)}
	mockBucket.items["test.pmtiles"] = fakeArchive(header, map[string]interface{}{}, tiles, false, Gzip)

	// Extract to a buffer
	var buf bytes.Buffer
	logger := log.New(io.Discard, "", 0)

	// Create a mock bucket that we can use with ExtractToWriter
	// We need to use a temp file since ExtractToWriter needs NormalizeBucketKey to work
	tmp := t.TempDir()
	assert.Nil(t, os.WriteFile(filepath.Join(tmp, "test.pmtiles"), mockBucket.items["test.pmtiles"], 0666))

	bucketURL, _, err := NormalizeBucketKey("", tmp, "")
	assert.Nil(t, err)

	err = ExtractToWriter(context.Background(), logger, bucketURL, "test.pmtiles", 0, 1, "", "", &buf, 0.05)
	assert.Nil(t, err)

	// Verify the extracted archive is valid
	extractedBytes := buf.Bytes()
	assert.True(t, len(extractedBytes) > 0)

	// Deserialize and verify header
	extractedHeader, err := DeserializeHeader(extractedBytes[0:HeaderV3LenBytes])
	assert.Nil(t, err)
	assert.Equal(t, TileType(Mvt), extractedHeader.TileType)
	assert.Equal(t, uint8(0), extractedHeader.MinZoom)
	assert.Equal(t, uint8(1), extractedHeader.MaxZoom)
	assert.True(t, extractedHeader.Clustered)
}

func TestExtractToWriterWithBbox(t *testing.T) {
	// Create archive with tiles across the world
	header := HeaderV3{
		TileType: Mvt,
		Clustered: true,
	}
	tiles := map[Zxy][]byte{
		{2, 0, 0}: {0, 1, 2, 3},  // Northwest
		{2, 3, 0}: {1, 2, 3, 4},  // Northeast
		{2, 0, 3}: {2, 3, 4, 5},  // Southwest
		{2, 3, 3}: {3, 4, 5, 6},  // Southeast
		{2, 1, 1}: {4, 5, 6, 7},  // Center
		{2, 2, 2}: {5, 6, 7, 8},  // Center
	}

	tmp := t.TempDir()
	archiveBytes := fakeArchive(header, map[string]interface{}{}, tiles, false, Gzip)
	assert.Nil(t, os.WriteFile(filepath.Join(tmp, "world.pmtiles"), archiveBytes, 0666))

	bucketURL, _, err := NormalizeBucketKey("", tmp, "")
	assert.Nil(t, err)

	// Extract only western hemisphere (x=0,1)
	var buf bytes.Buffer
	logger := log.New(io.Discard, "", 0)

	// bbox: min_lon, min_lat, max_lon, max_lat
	// Western hemisphere roughly: -180 to 0 degrees longitude
	err = ExtractToWriter(context.Background(), logger, bucketURL, "world.pmtiles", 2, 2, "", "-180,-85,0,85", &buf, 0.05)
	assert.Nil(t, err)

	// Verify we got some data
	extractedBytes := buf.Bytes()
	assert.True(t, len(extractedBytes) > 0)

	extractedHeader, err := DeserializeHeader(extractedBytes[0:HeaderV3LenBytes])
	assert.Nil(t, err)
	assert.Equal(t, uint8(2), extractedHeader.MinZoom)
	assert.Equal(t, uint8(2), extractedHeader.MaxZoom)
	// Should have fewer tiles than the original
	assert.True(t, extractedHeader.TileEntriesCount < 6)
}
