/*
 * Added by KoeCode (2026-11-11), not part of termux-app. See third_party/termux-terminal/README.md.
 */
package com.termux.terminal;

import static org.junit.Assert.assertArrayEquals;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

/**
 * The emulator through the app's seam: what a real pseudo-terminal sends
 * (src/test/resources/pty/capture.bin, written by capture.py running output.sh) goes in with append, in
 * whatever pieces the engine's terminal.out frames cut it, and the screen shows its text and colours.
 */
public class RemoteTerminalSessionTest {

    private static final int COLUMNS = 40;
    private static final int ROWS = 12;

    @Test
    public void simpleSuffixTracksUnicodeEditsAndRowReuse() {
        TerminalRow row = new TerminalRow(12, TextStyle.NORMAL);
        row.setChar(0, '界', 1);
        row.setChar(2, 'e', 2);
        row.setChar(2, 0x301, 2);
        row.setChar(3, 0x1f50e, 3);
        assertEquals(-1, row.simpleIndex(4));
        assertEquals(5, row.simpleIndex(5));
        row.setChar(5, 'x', 4);
        row.setChar(1, 'a', 5);
        row.setChar(6, 'y', 6);
        assertEquals(" ae\u0301🔎xy", new String(row.mText, 0, row.findStartOfColumn(7)));
        assertEquals(4, row.getStyle(5));
        assertEquals(6, row.getStyle(6));
        row.clear(TextStyle.NORMAL);
        assertEquals(0, row.simpleIndex(0));
        assertEquals(11, row.simpleIndex(11));
    }

    @Test
    public void printableRunsMatchSeparateBytesAcrossModesAndMargins() {
        for (String text : new String[]{
                "\033[32mplain text\033[3b\033[0m more text spanning the right margin!",
                "wide 界 and combining e\u0301\rreplace",
                "abcdef\r\033[4hinsert\033[4l overwrite",
                "\033(0lqqqk\033(B normal\033[?7l\033[39Gend",
                "\033]2;title\007\033[?69h\033[4;16s\033[4Gmargin wrapping text"
        }) {
            Fixture one = new Fixture();
            Fixture all = new Fixture();
            byte[] data = text.getBytes(StandardCharsets.UTF_8);
            for (byte b : data) one.session.append(new byte[]{b});
            all.session.append(data);
            assertEquals(one.emulator().getCursorCol(), all.emulator().getCursorCol());
            assertEquals(one.emulator().getCursorRow(), all.emulator().getCursorRow());
            for (int y = 0; y < ROWS; y++) {
                assertEquals(one.line(y), all.line(y));
                for (int x = 0; x < COLUMNS; x++)
                    assertEquals(one.emulator().getScreen().getStyleAt(y, x), all.emulator().getScreen().getStyleAt(y, x));
            }
        }
    }

    @Test
    public void firstMeasurementOnlyAllocatesVisibleRows() {
        Fixture f = new Fixture();
        f.session.updateSize(42, 31, 10, 20);
        TerminalBuffer screen = f.emulator().getScreen();
        assertEquals(31, Arrays.stream(screen.mLines).filter(row -> row != null).count());
        for (int i = 0; i < 50; i++)
            f.session.append(("line " + i + "\r\n").getBytes(StandardCharsets.UTF_8));
        assertEquals(20, screen.getActiveTranscriptRows());
        assertTrue(screen.getTranscriptText().startsWith("line 0\nline 1\n"));
        assertEquals("line 49", f.line(29));
    }

    @Test
    public void ptyOutputPaintsTextAndColours() throws IOException {
        Fixture f = new Fixture();
        f.session.append(capture());
        f.assertCaptureOnScreen();
        assertEquals(1, f.client.screenUpdates);
        assertEquals("the emulator answers nothing to plain output", 0, f.listener.input.size());
    }

    @Test
    public void framesCutAnywhereGiveTheSameScreen() throws IOException {
        byte[] capture = capture();
        // One byte at a time cuts every escape sequence and UTF-8 character; 7 cuts them at odd places.
        for (int size : new int[]{1, 7}) {
            Fixture f = new Fixture();
            for (int i = 0; i < capture.length; i += size) {
                f.session.append(Arrays.copyOfRange(capture, i, Math.min(capture.length, i + size)));
            }
            f.assertCaptureOnScreen();
        }
    }

    @Test
    public void defaultColoursAreTheApps() {
        Fixture f = new Fixture();
        int[] colors = f.emulator().mColors.mCurrentColors;
        assertEquals(0xff1a1a1e, colors[TextStyle.COLOR_INDEX_BACKGROUND]);
        assertEquals(0xffe5e5e5, colors[TextStyle.COLOR_INDEX_FOREGROUND]);
        assertEquals(RemoteTerminalSession.BACKGROUND_COLOR, colors[TextStyle.COLOR_INDEX_BACKGROUND]);
        assertEquals(RemoteTerminalSession.FOREGROUND_COLOR, colors[TextStyle.COLOR_INDEX_FOREGROUND]);
    }

    @Test
    public void typingGoesToTheListener() {
        Fixture f = new Fixture();
        f.session.write("ls\r");
        f.session.writeCodePoint(false, 'ñ');
        f.session.writeCodePoint(true, 'b'); // Alt+b: ESC b.
        assertEquals(3, f.listener.input.size());
        assertArrayEquals("ls\r".getBytes(StandardCharsets.UTF_8), f.listener.input.get(0));
        assertArrayEquals("ñ".getBytes(StandardCharsets.UTF_8), f.listener.input.get(1));
        assertArrayEquals(new byte[]{27, 'b'}, f.listener.input.get(2));
        assertEquals("typing does not paint", "", f.line(0));
    }

    @Test
    public void theEmulatorsAnswersGoToTheListener() {
        Fixture f = new Fixture();
        // A program asks where the cursor is (DSR 6): the answer is input for the remote terminal.
        f.session.append("ab\r\ncd\033[6n".getBytes(StandardCharsets.UTF_8));
        assertEquals(1, f.listener.input.size());
        assertEquals("\033[2;3R", new String(f.listener.input.get(0), StandardCharsets.UTF_8));
    }

    @Test
    public void theViewsSizeResizesTheEmulatorAndIsReported() {
        Fixture f = new Fixture();
        assertEquals(0, f.session.getViewColumns());

        f.session.updateSize(50, 20, 13, 15); // TerminalView after measuring itself.
        assertEquals(List.of("50x20"), f.listener.viewSizes);
        assertEquals(50, f.emulator().mColumns);
        assertEquals(20, f.emulator().mRows);

        f.session.updateSize(50, 20, 13, 15); // The same size again: nothing to report.
        assertEquals(1, f.listener.viewSizes.size());
    }

    @Test
    public void aFixedSizeKeepsTheEmulatorUntilItFollowsTheViewAgain() {
        Fixture f = new Fixture();
        f.session.updateSize(50, 20, 13, 15);

        f.session.updateSize(100, 30); // Another device drives.
        assertEquals(100, f.emulator().mColumns);
        assertEquals(30, f.emulator().mRows);

        f.session.updateSize(60, 25, 13, 15); // The view turns: reported, the emulator keeps the driver's size.
        assertEquals(List.of("50x20", "60x25"), f.listener.viewSizes);
        assertEquals(100, f.emulator().mColumns);

        f.session.followViewSize(); // This app drives.
        assertEquals(60, f.emulator().mColumns);
        assertEquals(25, f.emulator().mRows);
    }

    @Test
    public void clearEmptiesScreenScrollbackAndAlternateScreen() {
        Fixture f = new Fixture();
        StringBuilder many = new StringBuilder();
        for (int i = 0; i < 30; i++) many.append("line ").append(i).append("\r\n");
        f.session.append(many.toString().getBytes(StandardCharsets.UTF_8));
        f.session.append("\033[?1049h\033[31mfull screen".getBytes(StandardCharsets.UTF_8));
        assertTrue(f.emulator().isAlternateBufferActive());

        f.session.clear();

        assertFalse(f.emulator().isAlternateBufferActive());
        assertEquals(0, f.emulator().getScreen().getActiveTranscriptRows());
        for (int row = 0; row < ROWS; row++) assertEquals("", f.line(row));
        assertEquals(0, f.emulator().getCursorRow());
        assertEquals(0, f.emulator().getCursorCol());
        // The style is reset too: the next output is in the default colour.
        f.session.append("again".getBytes(StandardCharsets.UTF_8));
        assertEquals(TextStyle.COLOR_INDEX_FOREGROUND, f.foreColor(0, 0));
        assertEquals("again", f.line(0));
    }

    private static byte[] capture() throws IOException {
        try (InputStream in = RemoteTerminalSessionTest.class.getResourceAsStream("/pty/capture.bin")) {
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            byte[] buffer = new byte[1024];
            int read;
            while ((read = in.read(buffer)) != -1) out.write(buffer, 0, read);
            return out.toByteArray();
        }
    }

    private static final class Fixture {
        final RecordingListener listener = new RecordingListener();
        final RecordingClient client = new RecordingClient();
        final RemoteTerminalSession session = new RemoteTerminalSession(COLUMNS, ROWS, null, client, listener);

        TerminalEmulator emulator() {
            return session.getEmulator();
        }

        String line(int row) {
            return emulator().getScreen().getSelectedText(0, row, COLUMNS - 1, row).trim();
        }

        long style(int row, int column) {
            return emulator().getScreen().getStyleAt(row, column);
        }

        int foreColor(int row, int column) {
            return TextStyle.decodeForeColor(style(row, column));
        }

        boolean bold(int row, int column) {
            return (TextStyle.decodeEffect(style(row, column)) & TextStyle.CHARACTER_ATTRIBUTE_BOLD) != 0;
        }

        /** What output.sh writes, as the screen must show it. */
        void assertCaptureOnScreen() {
            assertEquals("plain line", line(0));
            assertEquals(TextStyle.COLOR_INDEX_FOREGROUND, foreColor(0, 0));

            assertEquals("red bold green", line(1));
            assertEquals(1, foreColor(1, 0)); // ESC[31m
            assertFalse(bold(1, 0));
            assertEquals(TextStyle.COLOR_INDEX_FOREGROUND, foreColor(1, 3)); // ESC[0m: the space.
            assertEquals(2, foreColor(1, 4)); // ESC[1;32m
            assertTrue(bold(1, 4));

            assertEquals("orange blue bg", line(2));
            assertEquals(202, foreColor(2, 0)); // ESC[38;5;202m
            assertEquals(21, TextStyle.decodeBackColor(style(2, 7))); // ESC[48;5;21m
            assertEquals(TextStyle.COLOR_INDEX_BACKGROUND, TextStyle.decodeBackColor(style(2, 0)));

            assertEquals("truecolor", line(3));
            assertEquals(0xff123456, foreColor(3, 0)); // ESC[38;2;18;52;86m

            assertEquals("tput blue", line(4)); // terminfo's setaf 4 and sgr0 (ESC(B ESC[m).
            assertEquals(4, foreColor(4, 0));
            assertEquals("tput 208 bold", line(5));
            assertEquals(208, foreColor(5, 0));
            assertTrue(bold(5, 0));

            assertEquals("tab     end", line(6)); // The tab stops every 8 columns.
            assertEquals("ñandú ✓", line(7));

            // smcup … rmcup: the full screen app's text went away with the alternate screen.
            assertFalse(emulator().isAlternateBufferActive());
            assertEquals("back", line(8));
            assertEquals(9, emulator().getCursorRow()); // The PTY's \r\n: back at the first column.
            assertEquals(0, emulator().getCursorCol());
        }
    }

    private static final class RecordingListener implements RemoteTerminalSession.Listener {
        final List<byte[]> input = new ArrayList<>();
        final List<String> viewSizes = new ArrayList<>();

        @Override
        public void onInput(byte[] bytes) {
            input.add(bytes);
        }

        @Override
        public void onViewSizeChanged(int columns, int rows) {
            viewSizes.add(columns + "x" + rows);
        }
    }

    private static final class RecordingClient implements TerminalSessionClient {
        int screenUpdates;

        @Override public void onTextChanged(TerminalSession changedSession) { screenUpdates++; }
        @Override public void onTitleChanged(TerminalSession changedSession) { }
        @Override public void onSessionFinished(TerminalSession finishedSession) { }
        @Override public void onCopyTextToClipboard(TerminalSession session, String text) { }
        @Override public void onPasteTextFromClipboard(TerminalSession session) { }
        @Override public void onBell(TerminalSession session) { }
        @Override public void onColorsChanged(TerminalSession session) { }
        @Override public void onTerminalCursorStateChange(boolean state) { }
        @Override public Integer getTerminalCursorStyle() { return null; }
        @Override public void logError(String tag, String message) { }
        @Override public void logWarn(String tag, String message) { }
        @Override public void logInfo(String tag, String message) { }
        @Override public void logDebug(String tag, String message) { }
        @Override public void logVerbose(String tag, String message) { }
        @Override public void logStackTraceWithMessage(String tag, String message, Exception e) { }
        @Override public void logStackTrace(String tag, Exception e) { }
    }
}
