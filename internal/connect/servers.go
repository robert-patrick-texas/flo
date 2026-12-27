package connect

import (
	"fmt"
	"io"
	"net/netip"
	"strconv"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

// mapping is what a client outside names. It leads to one server.
type mapping struct {
	address  netip.Addr
	protocol uint8
	port     uint16
}

// ReadServers reads the CSV of published servers. A row with a mistake is in Mistakes, with its line.
func ReadServers(in io.Reader) (*model.Import, error) {
	rows, err := openSheet(in, "published-servers")
	if err != nil {
		return nil, err
	}
	out := &model.Import{Servers: []model.ImportedServer{}}
	seen := map[mapping]int{}
	for n := 1; ; n++ {
		more, err := rows.next()
		if err != nil {
			return nil, err
		}
		if !more {
			return out, nil
		}
		if n > maxRanges {
			return nil, fmt.Errorf("the file has more than %d rows", maxRanges)
		}
		s, mistakes := server(rows)
		if len(mistakes) == 0 {
			key := mapping{s.PublicAddress, s.Protocol, s.PublicPort}
			if line := seen[key]; line != 0 {
				mistakes = []apitypes.FieldProblem{{Field: "public_port", Line: int64(s.Line), Message: fmt.Sprintf("is published on line %d too: keep one of the two", line)}}
			}
			seen[key] = s.Line
		}
		out.Servers = append(out.Servers, s)
		if out.Mistakes = append(out.Mistakes, mistakes...); len(out.Mistakes) >= maxMistakes {
			out.Mistakes = out.Mistakes[:maxMistakes]
			return out, nil
		}
	}
}

// server reads one row, with the columns in the order of model.CSVColumns.
func server(rows *sheet) (s model.ImportedServer, mistakes []apitypes.FieldProblem) {
	wrong := func(column int, format string, args ...any) {
		mistakes = append(mistakes, apitypes.FieldProblem{Field: model.CSVColumns["published-servers"][column], Line: int64(rows.line), Message: fmt.Sprintf(format, args...)})
	}
	address := func(column int) netip.Addr {
		a, err := netip.ParseAddr(rows.cell(column))
		if err != nil || a.Zone() != "" {
			wrong(column, "%.50q is not an address, such as 192.0.2.10", rows.cell(column))
		}
		return a.Unmap()
	}
	port := func(column int) uint16 {
		n, err := strconv.ParseUint(rows.cell(column), 10, 16)
		if err != nil {
			wrong(column, "%.50q is not a port from 1 to 65535, or 0 for all", rows.cell(column))
		}
		return uint16(n)
	}
	s = model.ImportedServer{Line: rows.line, Name: rows.cell(0), PublicAddress: address(2), PublicPort: port(3), ServerAddress: address(4), ServerPort: port(5), Site: rows.cell(6)}
	if s.Name == "" || len(s.Name) > 120 || !settings.OneLine(s.Name) {
		wrong(0, "must have 1 to 120 plain characters")
	}
	switch p := rows.cell(1); p {
	case "tcp":
		s.Protocol = 6
	case "udp":
		s.Protocol = 17
	default:
		n, err := strconv.ParseUint(p, 10, 8)
		if err != nil {
			wrong(1, "%.50q is not a protocol: use tcp, udp or a number up to 255", p)
		}
		s.Protocol = uint8(n)
	}
	if len(mistakes) == 0 && (s.PublicPort == 0) != (s.ServerPort == 0) {
		wrong(5, "must be 0 when the public port is 0, and only then: 0 is all ports")
	}
	return s, mistakes
}
