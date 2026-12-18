#!/usr/bin/env python3
"""Détecte les agents d'espace de travail orphelins.

Lit une liste JSON d'agents et classe chacun :
- dossier existant : rien à faire
- variable absente : conservé avec avertissement (on ne sait pas quoi décider)
- dossier absent sous un point de montage absent (/Volumes/<x>, /media/<x>/<y>, /mnt/<x>) :
  conservé avec avertissement (volume externe démonté, pas un vrai orphelin)
- dossier absent sinon : à retirer (espace de travail supprimé)

Deux modes d'entrée :
- {label, workspace_dir} : chemin déjà extrait (rétrocompatibilité)
- {label, raw} + --format launchctl|systemd : sortie brute, extraction faite ici
"""

from __future__ import annotations

import argparse
import json
import os
import shlex
from pathlib import Path


def _mount_point(path: str) -> Path | None:
    """Point de montage racine porté par le chemin, ou None hors volume externe."""
    parts = Path(path).parts
    # /Volumes/<nom>/...
    if len(parts) >= 3 and parts[:2] == (os.sep, "Volumes"):
        return Path(parts[0]) / parts[1] / parts[2]
    # /media/<user>/<nom>/... ou /mnt/<nom>/...
    if len(parts) >= 4 and parts[:2] == (os.sep, "media"):
        return Path(parts[0]) / parts[1] / parts[2] / parts[3]
    if len(parts) >= 3 and parts[:2] == (os.sep, "mnt"):
        return Path(parts[0]) / parts[1] / parts[2]
    return None


def extract_workspace_dir(raw: str, fmt: str) -> str:
    """Extrait DEVZONE_PORTS_WORKSPACE_DIR d'une sortie brute d'agent."""
    if not raw:
        return ""
    if fmt == "launchctl":
        for line in raw.splitlines():
            if "DEVZONE_PORTS_WORKSPACE_DIR" not in line:
                continue
            _, _, value = line.partition("DEVZONE_PORTS_WORKSPACE_DIR")
            # format : " => <valeur>" (launchctl print)
            if "=>" in value:
                value = value.split("=>", 1)[1]
            else:
                # tolérance : " = <valeur>"
                value = value.lstrip().lstrip("=").lstrip()
                return value.rstrip()
            return value.strip()
        return ""
    if fmt == "systemd":
        value = raw
        # Accepte "Environment=..." (show sans --value) ou la valeur brute (--value)
        stripped = raw.strip()
        if stripped.startswith("Environment="):
            value = stripped[len("Environment=") :]
        try:
            tokens = shlex.split(value)
        except ValueError:
            # Fallback : découpe naïve sur les espaces
            tokens = value.split()
        for token in tokens:
            if token.startswith("DEVZONE_PORTS_WORKSPACE_DIR="):
                return token.split("=", 1)[1]
        return ""
    raise ValueError(f"format inconnu: {fmt}")


def classify(workspace_dir: str) -> tuple[str, str | None]:
    """Retourne ('keep', raison|None) ou ('remove', None)."""
    if not workspace_dir:
        return "keep", "variable DEVZONE_PORTS_WORKSPACE_DIR absente"
    path = Path(workspace_dir)
    if path.exists():
        return "keep", None
    mount = _mount_point(workspace_dir)
    if mount is not None and not mount.exists():
        return "keep", f"volume démonté : {mount}"
    return "remove", None


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--agents",
        required=True,
        help="JSON : liste d'objets {label, workspace_dir} ou {label, raw}",
    )
    parser.add_argument(
        "--format",
        choices=["launchctl", "systemd"],
        help="Format de la sortie brute quand les agents portent 'raw'",
    )
    args = parser.parse_args()
    agents = json.loads(args.agents)

    remove: list[str] = []
    keep_warn: list[dict[str, str]] = []
    for agent in agents:
        label = agent["label"]
        if "raw" in agent:
            if not args.format:
                raise SystemExit("--format est requis quand les agents portent 'raw'")
            workspace_dir = extract_workspace_dir(agent.get("raw", ""), args.format)
        else:
            workspace_dir = agent.get("workspace_dir", "")
        action, reason = classify(workspace_dir)
        if action == "remove":
            remove.append(label)
        elif reason:
            keep_warn.append({"label": label, "reason": reason})

    print(json.dumps({"remove": remove, "keep_warn": keep_warn}, ensure_ascii=False))


if __name__ == "__main__":
    main()
