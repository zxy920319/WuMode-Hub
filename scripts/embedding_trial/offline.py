"""Verify the selection fallback after stopping the PC encoder."""

import json
import socket
from pathlib import Path

from measure import PORT
from rank import retrieve


def main():
    rows = json.loads(Path("lex.json").read_text(encoding="utf-8-sig"))
    case = next(row for row in rows if row["q"] == "门铃录像")
    assert case["lex"] == [17]

    def down():
        with socket.create_connection(("127.0.0.1", PORT), timeout=3):
            raise RuntimeError("stop the temporary PC service before testing")

    with socket.socket() as stalled:
        stalled.bind(("127.0.0.1", 0))
        stalled.listen()

        def timeout():
            with socket.create_connection(stalled.getsockname(), timeout=0.25) as peer:
                peer.recv(1)
                raise AssertionError("expected timeout")

        for encode in (down, timeout):
            result = retrieve(case["q"], case["lex"], encode, None, lambda: True)
            assert result == ([], [17])
            grants = iter([True, False])
            revoked = retrieve(case["q"], case["lex"], encode, None, grants.__next__)
            assert revoked == ([], [])
            print(encode.__name__, "authorized lexical hit, revoked empty")


if __name__ == "__main__":
    main()
