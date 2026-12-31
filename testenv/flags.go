package testenv

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

func serverTestCommand() []string {
	return []string{"-C", "server", testCommand}
}

func macRunnerArguments(arguments []string) ([]string, time.Duration, error) {
	values := make(map[string]string)

	for index := 0; index < len(arguments); index++ {
		name, value, assigned := strings.Cut(arguments[index], "=")
		name = strings.TrimPrefix(strings.TrimPrefix(name, "-"), "-")
		if !strings.HasPrefix(arguments[index], "-") ||
			!slices.Contains([]string{"run", "count", "timeout", "tags", "skip", "v"}, name) {
			return nil, 0, fixtureInputFailure(
				"macRunnerArguments",
				fmt.Errorf("%w %q", errUnsupportedGoTestArgument, arguments[index]),
			)
		}

		if _, duplicate := values[name]; duplicate {
			return nil, 0, fixtureInputFailure(
				"macRunnerArguments",
				fmt.Errorf("%w%s", errDuplicateGoTestFlag, name),
			)
		}

		if !assigned && name == "v" &&
			(index+1 == len(arguments) || strings.HasPrefix(arguments[index+1], "-")) {
			value, assigned = trueValue, true
		}

		if !assigned {
			index++
			if index >= len(arguments) {
				return nil, 0, fixtureInputFailure(
					"macRunnerArguments",
					fmt.Errorf("%w%s", errRequireAValueFor, name),
				)
			}

			value = arguments[index]
		}

		if (name == "skip" || name == "tags") && value == "" {
			return nil, 0, fixtureInputFailure(
				"macRunnerArguments",
				fmt.Errorf("%w%s", errRequireANonemptyValueFor, name),
			)
		}

		values[name] = value
	}

	count, err := strconv.Atoi(values["count"])
	if err != nil || count <= 0 {
		return nil, 0, errRequireAPositiveCount
	}

	timeout, err := time.ParseDuration(values["timeout"])
	if err != nil || timeout <= 0 {
		return nil, 0, errRequireAPositiveGoDurationForTimeout
	}

	if values["run"] == "" {
		return nil, 0, errRequireOneNonemptyRunExpression
	}

	if value, present := values["v"]; present {
		verbose, parseErr := strconv.ParseBool(value)
		if parseErr != nil || !verbose {
			return nil, 0, errVMustEnableVerboseOutput
		}
	}

	command := append(
		serverTestCommand(),
		"-tags="+macRunnerTags(values["tags"]),
		"-run",
		values["run"],
		"-count="+values["count"],
		"-timeout="+values["timeout"],
		"-v",
	)
	if skip, present := values["skip"]; present {
		command = append(command, "-skip", skip)
	}

	return append(command, "./internal/test/integration/..."), timeout, nil
}

func macRunnerTags(value string) string {
	tags := []string{"fdb"}

	for _, tag := range strings.FieldsFunc(
		value,
		func(character rune) bool { return character == ',' || character == ' ' },
	) {
		if !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}

	return strings.Join(tags, ",")
}
