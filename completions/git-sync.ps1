if (-not (Get-Variable -Name GitExtensionArgumentCompleters -Scope Global -ErrorAction SilentlyContinue)) {
    $global:GitExtensionArgumentCompleters = @{}
}
$global:GitExtensionArgumentCompleters['git-sync'] = {
    param([string]$prefix, [string[]]$arguments)
    $optionPrefix = $prefix.Trim('"', "'")
    if ($optionPrefix.StartsWith('-')) { $prefix = $optionPrefix }
    if ('--' -cin $arguments) { return }
    foreach ($name in '-h', '--help', '-v', '--version', '--autostash', '--no-autostash', '--prune') {
        if ($name.StartsWith($prefix, [StringComparison]::Ordinal)) { $name }
    }
}

# Share one Git completer across extensions.
$gitExtensionCompleter = {
    param($wordToComplete, $commandAst, $cursorPosition)
    $command = [IO.Path]::GetFileNameWithoutExtension($commandAst.GetCommandName())
    $arguments = @($commandAst.CommandElements | Select-Object -Skip 1 | Where-Object {
        $_.Extent.EndOffset -lt $cursorPosition
    } | ForEach-Object {
        if ($_ -is [System.Management.Automation.Language.StringConstantExpressionAst]) {
            $_.Value
        } else {
            $_.Extent.Text
        }
    })

    $start = 0
    $directories = @()
    if ($command -eq 'git') {
        for (; $start -lt $arguments.Count; $start++) {
            $argument = $arguments[$start]
            if ($argument -cin @('-C', '-c', '--git-dir', '--work-tree', '--namespace', '--config-env')) {
                $start++
                if ($argument -ceq '-C' -and $start -lt $arguments.Count) {
                    $directories += $arguments[$start]
                }
                continue
            }
            if ($argument.StartsWith('-')) { continue }

            $command = "git-$argument"
            $start++
            break
        }
    }

    $complete = $global:GitExtensionArgumentCompleters[$command]
    if ($complete) {
        & $complete $wordToComplete @($arguments | Select-Object -Skip $start) $directories
    } else {
        $name = [IO.Path]::GetFileName($commandAst.GetCommandName())
        $fallback = $global:GitExtensionFallbackCompleters[$name]
        if (-not $fallback -and $name -eq 'git.exe') {
            $fallback = $global:GitExtensionFallbackCompleters['git']
        }
        if (-not $fallback) { $fallback = $global:GitExtensionFallbackCompleters['native'] }
        if ($fallback) { & $fallback $wordToComplete $commandAst $cursorPosition }
    }
}

Register-ArgumentCompleter -Native -CommandName git-sync, git-sync.exe -ScriptBlock $gitExtensionCompleter

# PowerShell has no public API to read the existing native completers.
try {
    $flags = [Reflection.BindingFlags]'Instance, NonPublic'
    $context = $ExecutionContext.GetType().GetField('_context', $flags).GetValue($ExecutionContext)
    $registered = $context.GetType().GetProperty('NativeArgumentCompleters', $flags).GetValue($context)
} catch {
    $registered = $null
}
if ($null -eq $registered) {
    Write-Warning 'Could not register completions for git sync. Completions for git-sync are available.'
    return
}
if (-not (Get-Variable -Name GitExtensionDispatchers -Scope Global -ErrorAction SilentlyContinue)) {
    $global:GitExtensionDispatchers = @{}
    $global:GitExtensionFallbackCompleters = @{}
}
$global:GitExtensionFallbackCompleters['native'] = $registered['___ps::<native_fallback_key>@@___']
foreach ($name in 'git.exe', 'git') {
    if ($global:GitExtensionDispatchers[$name] -and
        [object]::ReferenceEquals($registered[$name], $global:GitExtensionDispatchers[$name])) { continue }
    $global:GitExtensionFallbackCompleters[$name] = $registered[$name]
    $global:GitExtensionDispatchers[$name] = $gitExtensionCompleter
    Register-ArgumentCompleter -Native -CommandName $name -ScriptBlock $gitExtensionCompleter
}
