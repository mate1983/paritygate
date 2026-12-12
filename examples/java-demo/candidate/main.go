// The candidate implements the same synthetic operation as LegacyProbe.
// Its small adapter speaks the ParityOracle protocol for exactly two ints.
package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
)

type value struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

func run() error {
	if len(os.Args) != 2 || (os.Args[1] != "add" && os.Args[1] != "subtract") {
		return fmt.Errorf("unknown operation")
	}
	s := bufio.NewScanner(os.Stdin)
	args := make([]value, 2)
	numbers := make([]int32, 2)
	for i := range args {
		if !s.Scan() {
			return fmt.Errorf("missing input")
		}
		raw, err := base64.StdEncoding.DecodeString(s.Text())
		if err != nil {
			return err
		}
		n, err := strconv.ParseInt(string(raw), 10, 32)
		if err != nil {
			return err
		}
		numbers[i] = int32(n)
		args[i] = value{Type: "int", Value: strconv.FormatInt(n, 10)}
	}
	if s.Scan() || s.Err() != nil {
		return fmt.Errorf("unexpected input")
	}
	result := numbers[0] + numbers[1] // int32 arithmetic matches Java int wrapping.
	if os.Args[1] == "subtract" {
		result = numbers[0] - numbers[1]
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Outcome       string  `json:"outcome"`
		Value         value   `json:"value"`
		Arguments     []value `json:"arguments"`
		ReceiverState string  `json:"receiverState"`
		Stdout        string  `json:"stdout"`
		Stderr        string  `json:"stderr"`
	}{"return", value{Type: "int", Value: strconv.FormatInt(int64(result), 10)}, args, "NONE", "", ""})
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "candidate adapter: invalid input")
		os.Exit(2)
	}
}
