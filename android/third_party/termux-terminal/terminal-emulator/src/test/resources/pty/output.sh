# What the capture runs, in sh with TERM=xterm-256color (capture.py): plain text, 16, 256 and true colours, tput
# (terminfo's own sequences), a tab, UTF-8 and the alternate screen. RemoteTerminalSessionTest reads capture.bin.
printf 'plain line\n'
printf '\033[31mred\033[0m \033[1;32mbold green\033[0m\n'
printf '\033[38;5;202morange\033[0m \033[48;5;21mblue bg\033[0m\n'
printf '\033[38;2;18;52;86mtruecolor\033[0m\n'
tput setaf 4; printf 'tput blue'; tput sgr0; printf '\n'
tput setaf 208; tput bold; printf 'tput 208 bold'; tput sgr0; printf '\n'
printf 'tab\tend\n'
printf 'ñandú ✓\n'
tput smcup; printf 'full screen app'; tput rmcup
printf 'back\n'
