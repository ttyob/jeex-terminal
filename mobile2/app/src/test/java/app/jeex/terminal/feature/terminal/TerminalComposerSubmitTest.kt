package app.jeex.terminal.feature.terminal

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TerminalComposerSubmitTest {
    @Test
    fun submitsEnterOnlyAfterTheServerAcknowledgesTheCompletePaste() {
        val events = mutableListOf<String>()
        var acknowledged: ((Boolean) -> Unit)? = null
        var delayed: Pair<Long, () -> Unit>? = null

        val accepted = submitTerminalComposerText(
            text = "hello Codex",
            bracketedPaste = true,
            sendText = { payload, done ->
                events += "text:" + payload.toString(Charsets.UTF_8)
                acknowledged = done
                true
            },
            schedule = { delay, action -> delayed = delay to action },
            writeEnter = { events += "enter" },
            onFailure = { events += "failure:$it" },
        )

        assertTrue(accepted)
        assertEquals(listOf("text:\u001B[200~hello Codex\u001B[201~"), events)
        assertNull(delayed)
        acknowledged?.invoke(true)
        assertEquals(TerminalComposerSubmitDelayMs, delayed?.first)
        delayed?.second?.invoke()
        assertEquals(listOf("text:\u001B[200~hello Codex\u001B[201~", "enter"), events)
    }

    @Test
    fun reportsImmediateAndServerSideFailuresWithoutSendingEnter() {
        var scheduleCalled = false
        val failures = mutableListOf<TerminalComposerFailure>()

        val accepted = submitTerminalComposerText(
            text = "hello",
            bracketedPaste = false,
            sendText = { _, _ -> false },
            schedule = { _, _ -> scheduleCalled = true },
            writeEnter = { failures += TerminalComposerFailure.NotSent },
            onFailure = { failures += it },
        )

        assertFalse(accepted)
        assertFalse(scheduleCalled)
        assertEquals(listOf(TerminalComposerFailure.NotSent), failures)

        var acknowledge: ((Boolean) -> Unit)? = null
        submitTerminalComposerText(
            text = "hello",
            bracketedPaste = false,
            sendText = { _, done -> acknowledge = done; true },
            schedule = { _, _ -> scheduleCalled = true },
            writeEnter = { failures += TerminalComposerFailure.NotSent },
            onFailure = { failures += it },
        )
        acknowledge?.invoke(false)

        assertFalse(scheduleCalled)
        assertEquals(
            listOf(TerminalComposerFailure.NotSent, TerminalComposerFailure.Rejected),
            failures,
        )
    }

    @Test
    fun normalizesTerminalLineBreaksAndStripsControlSequences() {
        val payload = terminalComposerPayload("first\r\nsecond\n\u001Bthird\u009B", bracketedPaste = false)

        assertEquals("first\rsecond\rthird", payload.toString(Charsets.UTF_8))
    }
}
