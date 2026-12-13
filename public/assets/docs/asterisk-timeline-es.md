# Cronología y Changelog de Versiones de Asterisk (2005–2026)

Asterisk alterna anualmente entre versiones **LTS** (*Long Term Support*: 4 años de soporte completo + 1 año de correcciones de seguridad) y **Standard** (1 año de soporte completo + 1 año de correcciones de seguridad).

---

## 1. Tabla de Ciclo de Vida: Versiones Activas y Recientes (2020–2026)

| Serie | Tipo | Lanzamiento | Solo seguridad | Fin de vida (EOL) | Estado (dic. 2026) |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **24.x** | LTS | 2026-11-05 | 2030-10-15 | 2031-10-15 | Soporte completo |
| **23.x** | Standard | 2025-10-15 | 2026-10-15 | 2027-10-15 | Soporte completo |
| **22.x** | LTS | 2024-10-16 | 2028-10-16 | 2029-10-16 | Soporte completo |
| **21.x** | Standard | 2023-10-18 | 2025-10-18 | 2026-10-18 | EOL |
| **20.x** | LTS | 2022-10-19 | 2026-10-19 | 2027-10-19 | Soporte completo |
| **19.x** | Standard | 2021-11-02 | 2022-11-02 | 2023-11-02 | EOL |
| **18.x** | LTS | 2020-10-20 | 2024-10-20 | 2025-10-20 | EOL |

---

## 2. Tabla de Ciclo de Vida: Versiones Históricas (2005–2019)

| Serie | Tipo | Lanzamiento | Fin de vida (EOL) | Estado |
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

## 3. Calendario Anual de Lanzamientos

Cada nueva rama mayor sigue un calendario estándar anual:
* **Aviso de nueva rama:** 1.er jueves de agosto.
* **Creación de la rama:** 2.º jueves de agosto.
* **Primer *Release Candidate* (RC1):** 2.º jueves de septiembre.
* **Lanzamiento oficial (.0):** 3.er jueves de octubre.

---

## 4. Changelog Resumido por Versión Mayor

### Ramas Actuales y Recientes (2020–2026)

* **Asterisk 24.x (LTS – 2026):** Se corta sobre la base de la rama 23 enfocada en estabilidad. Añade el modo `unbuffered` (`u` en dialstring) para `chan_websocket`, precisión de microsegundos (`DATETIME(6)`) en la tabla `queue_log` para MySQL/MariaDB y scripts de Alembic para `res_geolocation`.
* **Asterisk 23.x (Standard – 2025):** Introduce canales salientes para `chan_websocket` (con soporte DTMF y parámetros URI), el endpoint ARI `POST /channels/{channelId}/progress` y deshabilita `/httpstatus` por defecto por seguridad. Elimina `users.conf`, `DeadAGI` y `QUEUE_MEMBER_COUNT`.
* **Asterisk 22.x (LTS – 2024):** Consolida la base sin `chan_sip` ni `app_macro`. Agrega el evento ARI `ChannelToneDetected`, la variable `RECORD_TIME` en milisegundos para `app_record`, seguimiento de redirecciones SIP `3xx` en PJSIP y la opción `s()` en `MixMonitor` para retrasar el inicio de grabación.
* **Asterisk 21.x (Standard – 2023):** Versión marcada por la limpieza de código legado: elimina definitivamente `chan_sip` (haciendo obligatorio `chan_pjsip`), `app_macro` (reemplazado por `Gosub`), `res_monitor` (en favor de `MixMonitor`), `chan_alsa`, `chan_mgcp` y `chan_skinny`. También optimiza la selección de ruta de traducción entre códecs.
* **Asterisk 20.x (LTS – 2022):** Última versión LTS que conserva `chan_sip` y `app_macro` para facilitar migraciones. Incorpora soporte de geolocalización SIP (`res_geolocation` con PIDF-LO), mejoras en WebRTC y actualizaciones de seguridad en OpenSSL y PJSIP.
* **Asterisk 19.x (Standard – 2021):** Marca como obsoletos (`deprecated`) a `chan_alsa`, `chan_mgcp`, `chan_skinny` y `app_osplookup`, además de añadir soporte para STIR/SHAKEN en llamadas SIP y mejoras en ARI y PJSIP.
* **Asterisk 18.x (LTS – 2020):** Introduce soporte nativo para STIR/SHAKEN (autenticación de identidad de llamante), mejoras en `AudioSocket` para transmitir audio en tiempo real hacia aplicaciones externas, y actualizaciones importantes en el motor WebRTC.

### Ramas Históricas (2005–2019)

* **Asterisk 17.x (Standard – 2019):** Marca oficialmente como obsoleto a `chan_sip` y mejora el rendimiento de `chan_pjsip` bajo alta concurrencia, así como el soporte para transporte de medios en ARI.
* **Asterisk 16.x (LTS – 2018):** Marca como obsoletos `app_macro` y `res_monitor`. Mejora el soporte de video en conferencias (`ConfBridge` con SFU para WebRTC), añade la aplicación `StreamEcho` y optimiza el manejo de hilos en PJSIP.
* **Asterisk 15.x (Standard – 2017):** Introduce soporte multi-stream (múltiples flujos de audio/video en una misma llamada) y SFU (*Selective Forwarding Unit*) para videollamadas WebRTC, además de marcar `DeadAGI` como obsoleto.
* **Asterisk 14.x (Standard – 2016):** Añade reproducción remota de medios desde HTTP/HTTPS en ARI, mejoras en DNS asíncrono (`res_resolver_unbound`) y agrupación de contactos en PJSIP.
* **Asterisk 13.x (LTS – 2014):** Consolida la nueva arquitectura introducida en la rama 12, estabilizando `chan_pjsip`, ARI y el modelo de eventos AMI 2.0 para entornos de producción a largo plazo.
* **Asterisk 12.x (Standard – 2013):** Reescribe el núcleo de Asterisk: introduce el nuevo stack SIP basado en `pjproject` (`chan_pjsip`), la interfaz RESTful **ARI** (*Asterisk REST Interface*), un nuevo motor de *bridging* y la arquitectura de bus de mensajes interno *Stasis*.
* **Asterisk 11.x (LTS – 2012):** Incorpora el primer soporte inicial para **WebRTC** (ICE, STUN, TURN y WebSockets en `chan_sip`), el motor de conferencias `ConfBridge` mejorado y el driver `chan_motif` para Google Talk/Jingle.
* **Asterisk 10.x (Standard – 2011):** Introduce un motor de audio de banda ancha (*wideband*) capaz de mezclar y transcodificar tasas de muestreo superiores a 8 kHz (16 kHz, 32 kHz, 48 kHz, etc.) y añade soporte para el códec Opus/SLIN16.
* **Asterisk 1.8.x (LTS – 2010):** Añade soporte para IPv6 en SIP, integración con calendarios (CalDAV/Exchange), transmisión segura de medios mediante **SRTP**, el sistema de mensajería distribuida `CEL` (*Channel Event Logging*) y la función `MUTEAUDIO`.
* **Asterisk 1.6.x (Standard – 2008–2009):** Introduce `app_confbridge` como alternativa moderna a `MeetMe` (sin depender de hardware DAHDI/Zaptel), soporte para fax T.38 passthrough/gateway y mejoras en el dialplan (AEL2).
* **Asterisk 1.4.x (LTS – 2006):** Primera versión con etiqueta LTS; incorpora soporte inicial para RTP sobre TCP/TLS básico, el lenguaje de dialplan AEL, mejoras en Jabber/XMPP y separación de los paquetes `asterisk-addons` y `asterisk-sounds`.
* **Asterisk 1.2.x (2005):** Reestructura el sistema de CDR (*Call Detail Records*), introduce funciones de dialplan (`${FUNC()}`), soporte mejorado para Realtime (ODBC/MySQL) y colas de llamadas más flexibles.
