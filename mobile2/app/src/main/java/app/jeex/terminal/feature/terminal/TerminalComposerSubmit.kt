package app.jeex.terminal.feature.terminal

internal const val TerminalComposerSubmitDelayMs = 260L

private val terminalControlCharacters = Regex("[\\u001B\\u0080-\\u009F]")
private val terminalLineBreaks = Regex("\\r?\\n")

internal enum class TerminalComposerFailure {
    NotSent,
    Rejected,
}

internal fun terminalComposerPayload(text: String, bracketedPaste: Boolean): ByteArray {
    val sanitized = text
        .replace(terminalControlCharacters, "")
        .replace(terminalLineBreaks, "\r")
    val bytes = sanitized.toByteArray(Charsets.UTF_8)
    if (!bracketedPaste) return bytes
    return byteArrayOf(0x1B, '['.code.toByte(), '2'.code.toByte(), '0'.code.toByte(), '0'.code.toByte(), '~'.code.toByte()) +
        bytes +
        byteArrayOf(0x1B, '['.code.toByte(), '2'.code.toByte(), '0'.code.toByte(), '1'.code.toByte(), '~'.code.toByte())
}

/**
 * Wait until the server confirms that the complete paste reached the PTY, then
 * let the TUI consume it before sending a separate Enter key. Sending Enter on
 * a timer without that acknowledgement can overtake a slow mobile connection.
 */
internal fun submitTerminalComposerText(
    text: String,
    bracketedPaste: Boolean,
    sendText: (ByteArray, (Boolean) -> Unit) -> Boolean,
    schedule: (Long, () -> Unit) -> Unit,
    writeEnter: () -> Unit,
    onFailure: (TerminalComposerFailure) -> Unit,
): Boolean {
    val sent = sendText(terminalComposerPayload(text, bracketedPaste)) { written ->
        if (written) {
            schedule(TerminalComposerSubmitDelayMs, writeEnter)
        } else {
            onFailure(TerminalComposerFailure.Rejected)
        }
    }
    if (!sent) onFailure(TerminalComposerFailure.NotSent)
    return sent
}
