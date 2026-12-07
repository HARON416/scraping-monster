package main

import (
	"bufio"
	"fmt"
	"io"
	"net/url"
	"strings"
)

func localSearchURL(keyword, country, location string) string {
	params := url.Values{}
	params.Set("q", keyword+" in "+location+", "+country)
	params.Set("udm", "local")
	return "https://www.google.com/search?" + params.Encode()
}

func promptSearchURL(input io.Reader, output io.Writer) (string, error) {
	reader := bufio.NewReader(input)
	values := make([]string, 0, 3)
	for _, label := range []string{"Keyword", "Country", "State or city"} {
		for {
			if _, err := fmt.Fprintf(output, "%s: ", label); err != nil {
				return "", err
			}
			line, err := reader.ReadString('\n')
			if err != nil && err != io.EOF {
				return "", fmt.Errorf("read %s: %w", label, err)
			}
			value := strings.TrimSpace(line)
			if value != "" {
				values = append(values, value)
				break
			}
			if err == io.EOF {
				return "", fmt.Errorf("%s is required: input ended", label)
			}
			if _, err := fmt.Fprintln(output, "Please enter a value."); err != nil {
				return "", err
			}
		}
	}
	return localSearchURL(values[0], values[1], values[2]), nil
}
