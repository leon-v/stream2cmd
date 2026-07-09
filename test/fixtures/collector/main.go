package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
)

func main() {
	for _, arg := range os.Args[1:] {
		if arg == "--help" || arg == "-h" {
			fmt.Print("Usage: collector\n\nReads lines from stdin and prints them with instance count.\n")
			fmt.Println("  --get-stream2cmd-config")
			fmt.Println("  \tPrint stream2cmd remote config as JSON")
			return
		}
	}

	getStream2cmdConfig := flag.Bool("get-stream2cmd-config", false, "Print stream2cmd remote config as JSON")
	flag.Parse()

	if *getStream2cmdConfig {
		config := map[string]any{}

		if os.Getenv("STREAM2CMD_COLLECTOR_CONFIG") == "1" {
			config["prefix"] = "COL> "
		}

		json.NewEncoder(os.Stdout).Encode(config)
		return
	}

	collectorSeq := 1

	counterFile := os.Getenv("STREAM2CMD_COUNTER_FILE")
	if counterFile != "" {
		data, err := os.ReadFile(counterFile)
		if err == nil {
			n, err := strconv.Atoi(string(data))
			if err == nil {
				collectorSeq = n + 1
			}
		}

		_ = os.WriteFile(counterFile, []byte(strconv.Itoa(collectorSeq)), 0644)
	}

	lineNumber := 0
	scanner := bufio.NewScanner(os.Stdin)

	for scanner.Scan() {
		lineNumber++
		fmt.Printf("[C%dL%d] %s\n", collectorSeq, lineNumber, scanner.Text())
	}

	err := scanner.Err()
	if err != nil {
		fmt.Fprintf(os.Stderr, "collector: read error: %v\n", err)
		os.Exit(1)
	}
}
