# ThreadSpire Architecture & Roadmap

**Author:** Alkhalifi Zikri Hady  
**Status:** Phase 1 complete (CLI console), Phase 2 planned (3D visual workspace)

ThreadSpire is a kill-chain framework controlled from an interactive CLI, with a planned passive 3D web workspace.

## Architecture principles

- Console as the sole controller: module selection, option configuration, execution, and session management happen through `tsp>`.
- Passive visual workspace (Phase 2): the 3D web UI will read lifecycle events and structured results from the console rather than running commands directly.
- Common-tool adapters: focus on concise manifests and adapters for widely used tools (`john`, `nmap`, `ffuf`, `hashcat`, `dirsearch`, `gobuster`).

## Phase 1 (complete)

Implemented CLI foundation:
- Interactive console (`tsp>` and `tsp[<module-id>]>`) with readline, session history, native OS shell passthrough, and `cd`.
- 15-category module registry and `module.json` loader (`command` and `http`).
- Option validation (`string`, `integer`, `boolean`, `path`, `enum`, `conflicts`, CIDR `scope`) and `sensitive` value redaction.
- Asynchronous session manager (`running`, `completed`, `failed`, `cancelled`) with a 256 KiB log cap per session.
- Persistent JSON result and raw artifact storage.

## Phase 2 (planned)

### 1. Event stream and structured output
- Add per-tool output parsers (such as `nmap` XML, `ffuf` JSON, and `john` potfiles) writing to `structured_data` on execution results.
- Emit lifecycle events (`session_started`, `host_discovered`, `service_found`, `session_finished`) to the visualization backend so status and artifact links update in real time.
- Pass outputs from one module as inputs to the next.

### 2. 3D visual workspace
The 3D scene reflects console activity functionally:
- **Attacker Room**: operator environment with an avatar, activity monitor, and category objects that react when modules run.
- **Target Room**: created when recon or enumeration discovers a host, showing services, vulnerabilities, and connection lines (such as shells or pivots) back to the Attacker Room.

Visual object mapping by category:
- Recon: binoculars, radar, radio, map
- Enumeration: server rack, filing cabinet, microscope
- Vulnerability Analysis: magnifying glass, motherboard, X-ray machine
- Web App: browser workstation, portal, mirror, mailbox
- Exploitation: hammer, crossbow, blueprint, sword
- Password Attacks: combination safe, typewriter
- PrivEsc: ladder, crown, elevator, keycard
- Active Directory: miniature castle, family tree board, map, key
- Pivoting-Lateral Movement: bridge, tunnel, portal
- Shells: seashell, mobile phone
- Reporting-Templates, CMD-PowerShell, Network Analysis, Cryptography, Social Engineering: added incrementally alongside Phase 2 adapters.
