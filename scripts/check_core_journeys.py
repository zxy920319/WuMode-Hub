"""Run the opt-in Windows product journeys against disposable fixtures."""

import json
import os
from pathlib import Path
import subprocess
import sys
from urllib.parse import urlsplit


CASES = {
    "TestDeckClientJourney",
    "TestDeckBrowserPairing",
    "TestPairingExchangeVerdict",
    "TestBusinessAccess",
    "TestBusinessPickupRecovery",
    "TestBusinessSessionCLI",
    "TestMemoryWork",
    "TestMemorySpaces",
    "TestDeviceTicketMatrix",
    "TestFirstGoalBrowser",
}
REQUIRED = CASES | {
    "TestMemoryWork/isolated_CLI",
    "TestFirstGoalBrowser/desktop",
    "TestFirstGoalBrowser/touch",
    "TestBusinessSessionCLI/milestone_handoff",
    "TestDeviceTicketMatrix/competing_continuations_and_replay",
    "TestDeviceTicketMatrix/revoke_queued_writes",
    "TestDeviceTicketMatrix/edit_and_merge_while_running",
}
DECK = [
    "model_settings::assistant::three_mobile_projects_keep_independent_grants_after_restart",
    "model_settings::assistant::resume::receiver_resume_replays_only_same_registration_and_respects_forget",
    "model_settings::repair::tests::binding_restart_expiry_identity_revocation",
]


def main():
    env = os.environ.copy()
    if sys.platform != "win32" or urlsplit(env.get("WUMODE_TEST_POSTGRES", "")).hostname != "127.0.0.1":
        sys.exit("Use Windows and a disposable PostgreSQL instance at 127.0.0.1")
    for key in ("WUMODE_TEST_BUSINESS_EXE", "WUMODE_TEST_DECK_EXE", "PAIR_TEST_BINARY", "WUMODE_TEST_CLI_ROOT"):
        path = Path(env.get(key, ""))
        if not path.is_absolute() or not path.exists():
            sys.exit(f"Missing absolute path for {key}")
    model = env.get("WUMODE_JOURNEY_MODEL", "").strip()
    if not model or "cloud" in model.lower():
        sys.exit("Set WUMODE_JOURNEY_MODEL to a locally installed Ollama model")
    env.update(WUMODE_FIXTURE_MODEL=model, WUMODE_TEST_MERGED_HANDOFF="1",
               WUMODE_TEST_FIRST_GOAL="1", WUMODE_TEST_TICKET_HOOK="1",
               WUMODE_TEST_MILESTONE_NEXT="1", WUMODE_TEST_EXECUTION_REVIEW="1")
    for case in DECK:
        result = subprocess.run([env["WUMODE_TEST_DECK_EXE"], "--exact", case],
                                capture_output=True, check=True, timeout=60, text=True)
        if f"test {case} ... ok" not in result.stdout.splitlines():
            sys.exit(f"Missing Deck test result for {case}")
        print("PASS", case, flush=True)

    pattern = "^(" + "|".join(sorted(CASES)) + ")$"
    passed = set()
    skipped = set()
    with subprocess.Popen(["go", "test", "-json", "-count=1", "-timeout=15m",
                           "./cmd/core", "-run", pattern], env=env,
                          cwd=Path(__file__).resolve().parents[1], stdout=subprocess.PIPE) as proc:
        for line in proc.stdout:
            event = json.loads(line)
            name, action = event.get("Test"), event["Action"]
            if action == "pass" and name:
                passed.add(name)
                if name in REQUIRED:
                    print("PASS", name, flush=True)
            elif action in ("skip", "fail"):
                print(action.upper(), name or event.get("Package"), flush=True)
                if action == "skip":
                    skipped.add(name)
    missing = REQUIRED - passed
    if proc.returncode or missing or skipped:
        sys.exit(f"Journey check failed. Missing passes: {sorted(missing)}")
    print(f"Passed {len(passed)} Go tests including subtests and {len(DECK)} Deck tests")


if __name__ == "__main__":
    main()
