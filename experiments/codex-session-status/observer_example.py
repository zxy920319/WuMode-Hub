"""Print a project-specific Codex observer example. Does not install hooks."""
import argparse
import json
from uuid import UUID

EVENTS = (
    "SessionStart", "UserPromptSubmit", "PreModelRequest", "PreToolUse",
    "PermissionRequest", "PostToolUse", "SubagentStart", "SubagentStop",
    "Interrupt", "Stop", "SessionEnd",
)


def config(device: UUID, project: UUID):
    if not device.int or not project.int:
        raise ValueError("device and project must be nonzero")
    command = f"wumode --device {device} --project {project} activity codex"
    handler = {"type": "command", "command": command, "timeout": 3}
    return {"hooks": {name: [{"hooks": [handler]}] for name in EVENTS}}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--device", type=UUID, required=True)
    parser.add_argument("--project", type=UUID, required=True)
    args = parser.parse_args()
    print(json.dumps(config(args.device, args.project), indent=2))
