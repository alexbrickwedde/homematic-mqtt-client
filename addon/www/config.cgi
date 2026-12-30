#!/bin/tclsh
# The web server of the CCU runs every .cgi file with tclsh.
# The page itself, including the session check, is part of the program.
exec /usr/local/addons/homematic-mqtt/homematic-mqtt \
  -config /usr/local/etc/config/addons/homematic-mqtt/config.json \
  cgi /usr/local/etc/config/rc.d/homematic-mqtt <@stdin >@stdout 2>/dev/null
