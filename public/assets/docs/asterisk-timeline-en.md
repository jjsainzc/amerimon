# Asterisk Version Timeline and Changelog (2005–2026)

Asterisk alternates annually between **LTS** (*Long Term Support*: 4 years of full support + 1 year of security fixes) and **Standard** (1 year of full support + 1 year of security fixes) releases.

---

## 1. Lifecycle Table: Active and Recent Versions (2020–2026)

| Series | Type | Release Date | Security Fixes Only | End of Life (EOL) | Status (Dec 2026) |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **24.x** | LTS | 2026-11-05 | 2030-10-15 | 2031-10-15 | Full support |
| **23.x** | Standard | 2025-10-15 | 2026-10-15 | 2027-10-15 | Full support |
| **22.x** | LTS | 2024-10-16 | 2028-10-16 | 2029-10-16 | Full support |
| **21.x** | Standard | 2023-10-18 | 2025-10-18 | 2026-10-18 | EOL |
| **20.x** | LTS | 2022-10-19 | 2026-10-19 | 2027-10-19 | Full support |
| **19.x** | Standard | 2021-11-02 | 2022-11-02 | 2023-11-02 | EOL |
| **18.x** | LTS | 2020-10-20 | 2024-10-20 | 2025-10-20 | EOL |

---

## 2. Lifecycle Table: Historical Versions (2005–2019)

| Series | Type | Release Date | End of Life (EOL) | Status |
| :--- | :--- | :--- | :--- | :--- |
| **17.x** | Standard | 2019-10-28 | 2021-10-28 | EOL |
| **16.x** | LTS | 2018-10-09 | 2023-10-09 | EOL |
| **15.x** | Standard | 2017-10-03 | 2019-10-03 | EOL |
| **14.x** | Standard | 2016-09-26 | 2018-09-26 | EOL |
| **13.x** | LTS | 2014-10-24 | 2021-10-24 | EOL |
| **12.x** | Standard | 2013-12-20 | 2015-12-20 | EOL |
| **11.x** | LTS | 2012-10-25 | 2017-10-25 | EOL |
| **10.x** | Standard | 2011-12-15 | 2013-12-15 | EOL |
| **1.8.x** | LTS | 2010-10-21 | 2015-10-21 | EOL |
| **1.6.x** | Standard | 2008-10-01 (1.6.0) / 2009-04-27 (1.6.1) / 2009-12-18 (1.6.2) | 2012-04-21 | EOL |
| **1.4.x** | LTS | 2006-12-23 | 2012-04-21 | EOL |
| **1.2.x** | Standard | 2005-11-21 | 2010-11-21 | EOL |

---

## 3. Annual Release Schedule

Each new major branch follows a standard annual schedule:
* **New branch announcement:** 1st Thursday of August.
* **Branch creation:** 2nd Thursday of August.
* **First *Release Candidate* (RC1):** 2nd Thursday of September.
* **Official release (.0):** 3rd Thursday of October.

---

## 4. Summary Changelog by Major Version

### Current and Recent Branches (2020–2026)

* **Asterisk 24.x (LTS – 2026):** Cut from the branch 23 codebase with a focus on stability. Adds `unbuffered` mode (`u` in dialstring) for `chan_websocket`, microsecond precision (`DATETIME(6)`) in the `queue_log` table for MySQL/MariaDB, and Alembic scripts for `res_geolocation`.
* **Asterisk 23.x (Standard – 2025):** Introduces outbound channels for `chan_websocket` (with DTMF support and URI parameters), the ARI endpoint `POST /channels/{channelId}/progress`, and disables `/httpstatus` by default for security. Removes `users.conf`, `DeadAGI`, and `QUEUE_MEMBER_COUNT`.
* **Asterisk 22.x (LTS – 2024):** Consolidates the codebase without `chan_sip` or `app_macro`. Adds the ARI event `ChannelToneDetected`, the `RECORD_TIME` variable in milliseconds for `app_record`, SIP `3xx` redirect tracking in PJSIP, and the `s()` option in `MixMonitor` to delay recording start.
* **Asterisk 21.x (Standard – 2023):** Release marked by legacy code cleanup: permanently removes `chan_sip` (making `chan_pjsip` mandatory), `app_macro` (replaced by `Gosub`), `res_monitor` (in favor of `MixMonitor`), `chan_alsa`, `chan_mgcp`, and `chan_skinny`. Also optimizes codec translation path selection.
* **Asterisk 20.x (LTS – 2022):** Last LTS version to retain `chan_sip` and `app_macro` to ease migrations. Incorporates SIP geolocation support (`res_geolocation` with PIDF-LO), WebRTC improvements, and security updates in OpenSSL and PJSIP.
* **Asterisk 19.x (Standard – 2021):** Deprecates `chan_alsa`, `chan_mgcp`, `chan_skinny`, and `app_osplookup`, while adding support for STIR/SHAKEN in SIP calls and improvements in ARI and PJSIP.
* **Asterisk 18.x (LTS – 2020):** Introduces native support for STIR/SHAKEN (caller identity authentication), improvements in `AudioSocket` for streaming real-time audio to external applications, and major updates to the WebRTC engine.

### Historical Branches (2005–2019)

* **Asterisk 17.x (Standard – 2019):** Officially deprecates `chan_sip` and improves `chan_pjsip` performance under high concurrency, as well as media transport support in ARI.
* **Asterisk 16.x (LTS – 2018):** Deprecates `app_macro` and `res_monitor`. Enhances video conferencing support (`ConfBridge` with SFU for WebRTC), adds the `StreamEcho` application, and optimizes thread handling in PJSIP.
* **Asterisk 15.x (Standard – 2017):** Introduces multi-stream support (multiple audio/video streams in a single call) and SFU (*Selective Forwarding Unit*) for WebRTC video calls, in addition to deprecating `DeadAGI`.
* **Asterisk 14.x (Standard – 2016):** Adds remote media playback from HTTP/HTTPS in ARI, asynchronous DNS improvements (`res_resolver_unbound`), and contact grouping in PJSIP.
* **Asterisk 13.x (LTS – 2014):** Consolidates the new architecture introduced in branch 12, stabilizing `chan_pjsip`, ARI, and the AMI 2.0 event model for long-term production environments.
* **Asterisk 12.x (Standard – 2013):** Rewrites the core of Asterisk: introduces the new SIP stack based on `pjproject` (`chan_pjsip`), the RESTful interface **ARI** (*Asterisk REST Interface*), a new bridging engine, and the internal *Stasis* message bus architecture.
* **Asterisk 11.x (LTS – 2012):** Incorporates the first initial support for **WebRTC** (ICE, STUN, TURN, and WebSockets in `chan_sip`), the enhanced `ConfBridge` conferencing engine, and the `chan_motif` driver for Google Talk/Jingle.
* **Asterisk 10.x (Standard – 2011):** Introduces a wideband audio engine capable of mixing and transcoding sampling rates higher than 8 kHz (16 kHz, 32 kHz, 48 kHz, etc.) and adds support for the Opus/SLIN16 codec.
* **Asterisk 1.8.x (LTS – 2010):** Adds IPv6 support in SIP, calendar integration (CalDAV/Exchange), secure media transmission via **SRTP**, the distributed messaging system `CEL` (*Channel Event Logging*), and the `MUTEAUDIO` function.
* **Asterisk 1.6.x (Standard – 2008–2009):** Introduces `app_confbridge` as a modern alternative to `MeetMe` (without depending on DAHDI/Zaptel hardware), T.38 fax passthrough/gateway support, and dialplan improvements (AEL2).
* **Asterisk 1.4.x (LTS – 2006):** First version with the LTS label; incorporates initial support for basic RTP over TCP/TLS, the AEL dialplan language, Jabber/XMPP improvements, and separation of the `asterisk-addons` and `asterisk-sounds` packages.
* **Asterisk 1.2.x (2005):** Restructures the CDR (*Call Detail Records*) system, introduces dialplan functions (`${FUNC()}`), improved support for Realtime (ODBC/MySQL), and more flexible call queues.
