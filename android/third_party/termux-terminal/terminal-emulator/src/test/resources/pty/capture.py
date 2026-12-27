# Runs output.sh in a real pseudo-terminal and writes what the terminal side reads, byte for byte, to
# capture.bin (the PTY turns each \n into \r\n, as the engine's PTY does). From this folder:
#   python3 -I capture.py output.sh capture.bin
import os, pty, sys

pid, fd = pty.fork()
if pid == 0:
    os.environ['TERM'] = 'xterm-256color'
    os.execvp('sh', ['sh', sys.argv[1]])
out = b''
while True:
    try:
        chunk = os.read(fd, 4096)
    except OSError:  # EIO: the child closed the terminal.
        break
    if not chunk:
        break
    out += chunk
os.waitpid(pid, 0)
with open(sys.argv[2], 'wb') as f:
    f.write(out)
