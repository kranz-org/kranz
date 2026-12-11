package cli

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

func powershellCompletion(tree *Command) string {
	var output strings.Builder
	output.WriteString(`# kranz PowerShell completion
Register-ArgumentCompleter -Native -CommandName kranz, kranz.exe -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)

    $commands = @{
`)
	var writeCommand func(string, *Command)
	writeCommand = func(path string, command *Command) {
		flags := completionSpellings(completionOptions(command))
		sort.Strings(flags)
		options := completionOptions(command)
		fmt.Fprintf(&output, "        %s = @{ children = %s; flags = %s; values = %s }\n",
			quotePowerShell(path), powershellList(availableNames(command)), powershellList(slices.Compact(flags)), powershellValues(options))
		for _, child := range availableChildren(command) {
			writeCommand(strings.TrimSpace(path+" "+child.Name), child)
		}
	}
	writeCommand("", tree)

	globals := globalSpellings()
	sort.Strings(globals)
	fmt.Fprintf(&output, "    }\n    $globals = %s\n    $globalValues = %s\n", powershellList(globals), powershellValues(GlobalFlags()))

	output.WriteString(`
    $path = ''
    $pending = $null
    $hasOperand = $false
    foreach ($element in ($commandAst.CommandElements | Select-Object -Skip 1)) {
        if ($element.Extent.EndOffset -gt $cursorPosition -or
            ($wordToComplete -ne '' -and $element.Extent.EndOffset -eq $cursorPosition)) {
            break
        }
        $word = $element.Extent.Text
        if ($element -is [System.Management.Automation.Language.StringConstantExpressionAst]) {
            $word = $element.Value
        }
        if ($null -ne $pending) {
            $pending = $null
        } elseif ($word -eq '--') {
            return
        } elseif ($word.StartsWith('-')) {
            if ($commands[$path].values.ContainsKey($word) -or $globalValues.ContainsKey($word)) {
                $pending = $word
            }
        } elseif (-not $hasOperand) {
            $next = ($path + ' ' + $word).Trim()
            if ($commands.ContainsKey($next)) {
                $path = $next
            } else {
                $hasOperand = $true
            }
        }
    }

    $candidates = @()
    $resultType = 'ParameterValue'
    if ($null -ne $pending) {
        $candidates = $commands[$path].values[$pending]
        if ($null -eq $candidates) {
            $candidates = $globalValues[$pending]
        }
    } elseif ($wordToComplete.StartsWith('-')) {
        $resultType = 'ParameterName'
        $candidates = @($globals + $commands[$path].flags | Sort-Object -Unique)
    } elseif (-not $hasOperand) {
        $candidates = $commands[$path].children
    }
    foreach ($candidate in $candidates) {
        if ($candidate.StartsWith($wordToComplete, [StringComparison]::OrdinalIgnoreCase)) {
            [System.Management.Automation.CompletionResult]::new($candidate, $candidate, $resultType, $candidate)
        }
    }
}
`)
	return output.String()
}

func powershellValues(options []Option) string {
	var entries []string
	seen := make(map[string]bool)
	for _, option := range options {
		if !option.TakesValue() {
			continue
		}
		values := append([]string(nil), option.Values...)
		sort.Strings(values)
		for _, spelling := range option.Spellings() {
			if !seen[spelling] {
				entries = append(entries, quotePowerShell(spelling)+" = "+powershellList(values))
				seen[spelling] = true
			}
		}
	}
	sort.Strings(entries)
	return "@{" + strings.Join(entries, "; ") + "}"
}

func powershellList(words []string) string {
	quoted := make([]string, len(words))
	for index, word := range words {
		quoted[index] = quotePowerShell(word)
	}
	return "@(" + strings.Join(quoted, ", ") + ")"
}

func quotePowerShell(text string) string {
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}
