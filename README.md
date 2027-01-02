# Homematic MQTT

Add-on für RaspberryMatic, OpenCCU und CCU3, das Homematic- und Homematic-IP-Geräte
per MQTT an Home Assistant anbindet. Home Assistant findet die Geräte über MQTT
Discovery von selbst, sie müssen nicht einzeln eingerichtet werden.

Das Projekt ist aus der [XML-API](https://github.com/homematic-community/XML-API)
hervorgegangen, enthält deren HTTP-Schnittstelle aber nicht mehr. Beide Add-ons
lassen sich nebeneinander installieren.

## Unterstützte Geräte

Eine Geräteliste gibt es nicht: Der Dienst fragt die Beschreibung jedes Geräts bei der
CCU ab. Neue Gerätetypen funktionieren daher, sobald die CCU sie kennt.

| Homematic | Home Assistant |
|---|---|
| Schaltaktoren | `switch` |
| Dimmer | `light` |
| Jalousien und Rollläden | `cover` |
| Fenster-, Bewegungs- und Präsenzmelder | `binary_sensor` |
| Taster und Fernbedienungen | `event` |
| Messwerte | `sensor` |
| Systemvariablen | Gerät `SYS`, siehe unten |
| Unbekannte Datenpunkte | passend zum Datentyp, einstellbare sind zunächst deaktiviert |

Noch nicht umgesetzt:

- Thermostate erscheinen als einzelne Werte, nicht als `climate`.
- Die Lamellen von Jalousien lassen sich nicht über das `cover` verstellen.
- Programme und CUxD-Geräte werden nicht übertragen.

## Installation

1. Paket bauen (`./build.sh`, benötigt Go).
2. In der WebUI unter *Einstellungen » Systemsteuerung » Zusatzsoftware*
   `dist/homematic-mqtt-<Version>.tar.gz` installieren.
3. Dort beim Add-on auf *Einstellen* klicken und den MQTT-Broker eintragen.

Nach der Installation ist **Nur lesen** aktiv: Werte werden übertragen, Befehle aus Home
Assistant aber nicht ausgeführt. Zum Steuern den Haken auf der Einstellungsseite entfernen.

Bei der Deinstallation werden auch die Einstellungen und die Einträge auf dem Broker gelöscht.

## Topics

| Topic | Inhalt |
|---|---|
| `homematic/bridge/state` | `online` oder `offline` |
| `homematic/status/<Gerät>/<Kanal>/<Datenpunkt>` | aktueller Wert (retained) |
| `homematic/status/<Gerät>/<Kanal>/event` | Tastendruck, z. B. `{"event_type":"press_short"}` |
| `homematic/set/<Gerät>/<Kanal>/<Datenpunkt>` | Befehl |
| `homematic/status/SYS/<Name>` | Wert einer Systemvariablen (retained) |
| `homematic/set/SYS/<Name>` | Systemvariable setzen |
| `homeassistant/device/hm_<Gerät>/config` | Discovery |

Beispiel: `homematic/set/ABC1234567/1/LEVEL` mit `0.5` dimmt auf 50 %. Jalousien nehmen
zusätzlich `OPEN`, `CLOSE` und `STOP` unter `COVER` an. Befehle mit Retain-Flag und
Schreibzugriffe auf den Wartungskanal 0 werden ignoriert.

Geht eine Meldung der CCU verloren, wäre der Wert auf dem Broker bis zur nächsten Meldung
falsch. Deshalb vergleicht der Dienst die Werte etwa jede Minute mit denen, die in der CCU
gespeichert sind, und sendet nur Abweichungen. Das verursacht keinen Funkverkehr. Jede
Korrektur steht als `missed event, state corrected` im Protokoll.

## Systemvariablen

Alle Systemvariablen erscheinen als ein Gerät mit dem Namen `SYS`:

| Systemvariable | Home Assistant |
|---|---|
| Logikwert | `switch` |
| Werteliste | `select` |
| Zahl | `number` |
| Zeichenkette | `text` |
| Alarm | `binary_sensor`, nur lesbar |
| Intern, z. B. Anzahl der Servicemeldungen | nur lesbar, zunächst deaktiviert |

Im Topic steht der Name der Variablen. Umlaute werden umschrieben, alle anderen Zeichen außer
Buchstaben, Ziffern, `_` und `-` werden zu `_`. Ist ein Name schon vergeben, wird die ID
angehängt.

Die CCU meldet Änderungen an Systemvariablen nicht. Der Dienst fragt sie deshalb alle 10 Sekunden
ab (bei einer langsamen CCU seltener) und nach jedem Befehl sofort. Er sendet nur Änderungen. Neue,
umbenannte und gelöschte Variablen werden dabei erkannt. Setzen löst auf der CCU dieselben
Programme aus wie in der WebUI.

## Programm für die Tasten

Die CCU empfängt `PRESS_SHORT` und `PRESS_LONG` nur von Tasten, die in einem Programm oder
einer Verknüpfung verwendet werden. Deshalb legt der Dienst auf der CCU das Programm
`homematic-mqtt-client Tasten` an (der vordere Teil ist die `client_id`). Es enthält alle
Tasten der gewählten Schnittstellen und führt nichts aus. Der Dienst ergänzt neue Tasten,
entfernt gelöschte und legt das Programm wieder an, wenn es fehlt oder inaktiv ist. Andere
Programme ändert er nicht.

- Mit **Nur lesen** wird das Programm nicht angelegt oder geändert.
- Die CCU überträgt die Änderung an die Geräte. Bei batteriebetriebenen Geräten kann dafür
  „Konfigurationsdaten stehen zur Übertragung an“ erscheinen, bis eine Taste gedrückt oder der
  Anlernmodus gestartet wird.
- Bei der Deinstallation und mit `purge` wird es gelöscht, außer mit **Nur lesen**.

## Betrieb ohne Add-on

Der Dienst läuft auch auf einem anderen Rechner, wenn die CCU ihn über den Callback-Port
(Standard 9126) erreichen kann und ihre Firewall den Zugriff erlaubt:

```
cp config.example.json config.json      # anpassen
go run ./cmd/homematic-mqtt run
```

Weitere Befehle: `snapshot` und `plan` zeigen, was für die eigenen Geräte angelegt würde,
`purge` löscht alle eigenen Einträge vom Broker und das Programm für die Tasten.

Das Protokoll steht auf der CCU im Systemprotokoll unter `homematic-mqtt`.

## Lizenz

GPL-3.0, siehe [LICENSE](LICENSE).
