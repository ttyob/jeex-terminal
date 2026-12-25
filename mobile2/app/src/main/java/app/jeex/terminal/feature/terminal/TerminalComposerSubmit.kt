package app.jeex.terminal.feature.terminal

internal const val TerminalComposerSubmitDelayMs = 120L

/**
 * Let the TUI consume pasted text before sending a separate Enter key. Sending
 * both in one burst lets Codex receive CR as part of the paste and insert a new
 * line without submitting the prompt.
 */
internal fun submitTerminalComposerText(
    text: String,
    writeText: (String) -> Unit,
    schedule: (Long, () -> Unit) -> Unit,
    writeEnter: () -> Unit,
) {
    writeText(text)
    schedule(TerminalComposerSubmitDelayMs, writeEnter)
}
