package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	chart "github.com/shenjing023/KLineChart-nsgo"
)

func loadCSV(src io.Reader) ([]chart.Bar, error) {
	r := csv.NewReader(src)
	r.FieldsPerRecord = 6
	header, err := r.Read()
	if err != nil {
		return nil, err
	}
	for i, name := range []string{"timestamp", "open", "high", "low", "close", "volume"} {
		if strings.ToLower(strings.TrimSpace(header[i])) != name {
			return nil, fmt.Errorf("unexpected CSV column %d (expected %s)", i+1, name)
		}
	}
	out := make([]chart.Bar, 0, 1024)
	for row := 2; ; row++ {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		ts, err := strconv.ParseInt(strings.TrimSpace(record[0]), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("row %d timestamp: %w", row, err)
		}
		v := [5]float64{}
		for i := range v {
			v[i], err = strconv.ParseFloat(strings.TrimSpace(record[i+1]), 64)
			if err != nil {
				return nil, fmt.Errorf("row %d column %d: %w", row, i+2, err)
			}
		}
		out = append(out, chart.Bar{Timestamp: ts, Open: v[0], High: v[1], Low: v[2], Close: v[3], Volume: v[4]})
	}
	if len(out) == 0 {
		return nil, errors.New("CSV contains no bars")
	}
	return out, chart.ValidateData(out)
}
