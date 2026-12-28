package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"sort"

	"github.com/onohiroki/rayweaver/internal/types"
	"gopkg.in/yaml.v3"
)

// seedStream writes a sweep's pipeline document as the campaign grows: the
// settled head (the input document) first, then one flow-style line per usable
// seed, then the campaign summary last. The candidate list is append-only and
// each record is written with a single Write, so a run that is stopped between
// records still leaves a valid document of the seeds found so far; only a
// summary that has not been reached is missing.
type seedStream struct {
	w   io.Writer
	err error
}

func newSeedStream(w io.Writer) *seedStream {
	return &seedStream{w: w}
}

// header writes the part of the document that never changes: the input
// document, with its metadata stamped, and an open (empty) candidate list.
func (s *seedStream) header(in types.Input) {
	block, err := marshalIndent(types.Output{Input: in}, 0)
	if err != nil {
		s.err = err
		return
	}
	var buf bytes.Buffer
	buf.Write(block)
	buf.WriteString("seed_candidates:\n")
	s.write(buf.Bytes())
}

// record appends one seed as a single flow-style mapping. The line is the
// format's unit: it carries the whole record, so a reader can rebuild the lens
// from the document without opening a saved file.
func (s *seedStream) record(r types.SeedRecord) {
	var node yaml.Node
	if err := node.Encode(r); err != nil {
		s.setErr(err)
		return
	}
	node.Style = yaml.FlowStyle
	line, err := yaml.Marshal(&node)
	if err != nil {
		s.setErr(err)
		return
	}
	var buf bytes.Buffer
	buf.WriteString("    - ")
	buf.Write(line)
	s.write(buf.Bytes())
}

// complete closes the document with the campaign summary, which is the only
// part that needs the whole run.
func (s *seedStream) complete(sum types.SeedSweepResult) {
	block, err := marshalIndent(types.Output{SeedSweepResult: &sum}, 0)
	if err != nil {
		s.setErr(err)
		return
	}
	s.write(block)
}

func (s *seedStream) write(b []byte) {
	if s.err != nil {
		return
	}
	if _, err := s.w.Write(b); err != nil {
		s.setErr(err)
	}
}

func (s *seedStream) setErr(err error) {
	if s.err == nil {
		s.err = err
	}
}

// seedRecordEvent is the campaign log's per-seed line: the record itself, with
// the event name. The sweep writes it when the chunk completes, so a killed
// chunk leaves no half-recorded seed and --resume re-runs it clean.
func seedRecordEvent(r types.SeedRecord) map[string]any {
	ev := map[string]any{"event": "seed"}
	b, err := json.Marshal(r)
	if err != nil {
		return ev
	}
	var fields map[string]any
	if json.Unmarshal(b, &fields) != nil {
		return ev
	}
	for k, v := range fields {
		ev[k] = v
	}
	return ev
}

// readSweepRecords rebuilds the campaign's usable seeds from its JSONL log.
// A chunk that was re-run appends its records again, and the last occurrence of
// a (chunk, sample_index) wins: the campaign's record set is its current one,
// not every seed any run ever found.
func readSweepRecords(path string) []types.SeedRecord {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	byKey := make(map[[2]int]types.SeedRecord)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var ev struct {
			Event string `json:"event"`
			types.SeedRecord
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil || ev.Event != "seed" {
			continue
		}
		byKey[[2]int{ev.Chunk, ev.SampleIndex}] = ev.SeedRecord
	}
	out := make([]types.SeedRecord, 0, len(byKey))
	for _, r := range byKey {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Chunk != out[j].Chunk {
			return out[i].Chunk < out[j].Chunk
		}
		return out[i].SampleIndex < out[j].SampleIndex
	})
	return out
}
