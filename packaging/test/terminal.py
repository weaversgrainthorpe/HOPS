"""Types a command in a terminal window of its own, for the install.sh tests, and does what a person does there.

    terminal.py <user> <command> [<text to wait for> <what is then typed>]...

What is typed goes in as it is, with \\n for Enter and \\x03 for Ctrl+C; "close" closes the window. What the window
showed goes to the standard output, and its exit code is the command's (129 when the window was closed).
"""

import os
import pty
import pwd
import select
import sys
import time

user, command, steps = sys.argv[1], sys.argv[2], sys.argv[3:]
pid, window = pty.fork()
if pid == 0:
    who = pwd.getpwnam(user)
    os.initgroups(user, who.pw_gid)
    os.setgid(who.pw_gid)
    os.setuid(who.pw_uid)
    os.execvp("bash", ["bash", "-c", command + "; exit $?"])

seen, end = b"", time.time() + 60
while True:
    if time.time() > end:
        print("terminal.py: no end after 60 seconds, having shown: " + seen.decode(errors="replace"))
        sys.exit(99)
    if steps and steps[0].encode() in seen:
        what = steps[1]
        steps = steps[2:]
        time.sleep(0.3)
        if what == "close":
            os.close(window)
            os.waitpid(pid, 0)
            sys.stdout.write(seen.decode(errors="replace"))
            sys.exit(129)
        os.write(window, what.encode().decode("unicode_escape").encode())
    if not select.select([window], [], [], 0.2)[0]:
        continue
    try:
        got = os.read(window, 65536)
    except OSError:  # the last program in it has ended
        break
    if not got:
        break
    seen += got
sys.stdout.write(seen.decode(errors="replace").replace("\r\n", "\n"))
sys.stdout.flush()
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))
