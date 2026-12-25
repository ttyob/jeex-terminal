package app.jeex.terminal.feature.terminal

import org.junit.Assert.assertEquals
import org.junit.Test

class TerminalComposerSubmitTest {
    @Test
    fun submitsEnterOnlyAfterTheTextWasWrittenAndTheDelayElapsed() {
        val events = mutableListOf<String>()
        var delayed: Pair<Long, () -> Unit>? = null

        submitTerminalComposerText(
            text = "hello Codex",
            writeText = { events += "text:$it" },
            schedule = { delay, action -> delayed = delay to action },
            writeEnter = { events += "enter" },
        )

        assertEquals(listOf("text:hello Codex"), events)
        assertEquals(TerminalComposerSubmitDelayMs, delayed?.first)
        delayed?.second?.invoke()
        assertEquals(listOf("text:hello Codex", "enter"), events)
    }
}
