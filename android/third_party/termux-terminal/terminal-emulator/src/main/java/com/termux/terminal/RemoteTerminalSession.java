/*
 * Added by KoeCode (2026-11-11), not part of termux-app: the session of a terminal whose pseudo-terminal
 * runs in the KoeCode engine, on another machine. See third_party/termux-terminal/README.md.
 */
package com.termux.terminal;

import java.util.Arrays;

/**
 * A terminal whose process is remote: the engine's output goes in through
 * {@link #append(byte[])}, what the user types comes out through {@link Listener#onInput(byte[])} (the
 * app sends it as {@code terminal.in}), and the size is the view's own or the one the driver fixed.
 * <p>
 * No threads and no process: every method must be called on the main thread, as TerminalView does.
 */
public final class RemoteTerminalSession extends TerminalSession {

    /** The app's terminal background, #1a1a1e (the iPhone's ProcessOutputScreen). */
    public static final int BACKGROUND_COLOR = 0xff1a1a1e;
    /** The app's terminal text, #e5e5e5. */
    public static final int FOREGROUND_COLOR = 0xffe5e5e5;

    static {
        // The emulator's default colors are a process-wide scheme (TerminalColors.COLOR_SCHEME), copied by
        // every emulator when created or reset: set before the first one exists.
        int[] defaults = TerminalColors.COLOR_SCHEME.mDefaultColors;
        defaults[TextStyle.COLOR_INDEX_BACKGROUND] = BACKGROUND_COLOR;
        defaults[TextStyle.COLOR_INDEX_FOREGROUND] = FOREGROUND_COLOR;
        defaults[TextStyle.COLOR_INDEX_CURSOR] = FOREGROUND_COLOR;
    }

    /**
     * Exits the alternate screen (DECRST 1049) and resets to the initial state (RIS), which clears the
     * screen and the scrollback: the same emulator object, so a TerminalView showing it needs no new one.
     */
    private static final byte[] CLEAR_SEQUENCE = "\033[?1049l\033c".getBytes(java.nio.charset.StandardCharsets.US_ASCII);

    /** What the session tells its owner. */
    public interface Listener {
        /** Bytes for the remote terminal: typed by the user, pasted, or the emulator's answers to queries. */
        void onInput(byte[] bytes);

        /** The columns and rows the view can show, each time the view measures a different size. */
        void onViewSizeChanged(int columns, int rows);
    }

    private final Listener mListener;
    private int mCellWidthPixels;
    private int mCellHeightPixels;
    /** The view's size in cells, 0 until the view has measured itself. */
    private int mViewColumns;
    private int mViewRows;
    /** Whether the emulator keeps the size of {@link #updateSize(int, int)} instead of the view's. */
    private boolean mFixedSize;

    /**
     * @param columns        the emulator's columns until the view measures itself (at least 2)
     * @param rows           the emulator's rows until then (at least 2)
     * @param transcriptRows the scrollback, or null for the emulator's default
     */
    public RemoteTerminalSession(int columns, int rows, Integer transcriptRows, TerminalSessionClient client, Listener listener) {
        super(client);
        mListener = listener;
        mEmulator = new TerminalEmulator(this, columns, rows, 0, 0, transcriptRows, client);
    }

    /** The engine's output, in order: the emulator interprets it and the view is told to repaint. */
    public void append(byte[] bytes) {
        mEmulator.append(bytes, bytes.length);
        notifyScreenUpdate();
    }

    /**
     * Clears the screen, the scrollback and the emulator's state: before the engine sends its whole buffer
     * again (a new subscription), so nothing is painted twice.
     */
    public void clear() {
        mEmulator.append(CLEAR_SEQUENCE, CLEAR_SEQUENCE.length);
        notifyScreenUpdate();
    }

    /** Input for the remote terminal goes to the listener, never to a local process. */
    @Override
    public void write(byte[] data, int offset, int count) {
        if (count <= 0) return;
        mListener.onInput(Arrays.copyOfRange(data, offset, offset + count));
    }

    /**
     * Fixes the emulator at the given size (the driver's, when another device drives) until
     * {@link #followViewSize()}; the view's own size is still reported to the listener.
     */
    public void updateSize(int columns, int rows) {
        mFixedSize = true;
        resizeEmulator(columns, rows);
    }

    /** The emulator takes the view's size again, now and whenever the view changes (this app drives). */
    public void followViewSize() {
        mFixedSize = false;
        if (mViewColumns > 0 && mViewRows > 0) resizeEmulator(mViewColumns, mViewRows);
    }

    /** Called by TerminalView with the size it can show. */
    @Override
    public void updateSize(int columns, int rows, int cellWidthPixels, int cellHeightPixels) {
        mCellWidthPixels = cellWidthPixels;
        mCellHeightPixels = cellHeightPixels;
        boolean changed = columns != mViewColumns || rows != mViewRows;
        mViewColumns = columns;
        mViewRows = rows;
        if (!mFixedSize) resizeEmulator(columns, rows);
        if (changed) mListener.onViewSizeChanged(columns, rows);
    }

    /** The view's columns, 0 until it has measured itself. */
    public int getViewColumns() {
        return mViewColumns;
    }

    /** The view's rows, 0 until it has measured itself. */
    public int getViewRows() {
        return mViewRows;
    }

    private void resizeEmulator(int columns, int rows) {
        mEmulator.resize(columns, rows, mCellWidthPixels, mCellHeightPixels);
        notifyScreenUpdate();
    }

}
