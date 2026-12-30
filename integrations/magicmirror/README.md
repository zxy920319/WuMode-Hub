# Read-only calendar consumers

Create separate revocable grants for the project or personal series each device may show. Use a valid TLS chain. Keep each feed credential in the consumer's protected configuration. Do not include credentials in a URL, browser configuration, debug output or screenshots.

## Home Assistant

1. Add Remote Calendar with the HTTPS Core origin and path `/feeds/calendar.ics`. Leave TLS verification enabled. Name the calendar and enter username `wumode` and the feed token as password when challenged.
2. Run `homeassistant.update_entity` on this calendar and check its next event. The tested HA version has a one-day coordinator interval. Configure a shorter refresh only if necessary. Refreshing a calendar does not send reminders.
3. For an optional display refresh, use an HA time pattern trigger every 15 minutes and an action calling `homeassistant.update_entity` for just this entity. Avoid duplicating the Core notification schedule.
4. To remove the integration, delete only this calendar entry and revoke its grant. No write-back or completion callback is authorized.

## MagicMirror² with MMM-LocalPhotos

Copy `MMM-WuModeAgenda` under the server's modules directory and add it alongside MMM-LocalPhotos in the local configuration.

```js
{ module: 'MMM-WuModeAgenda', position: 'top_left', config: { limit: 3, refreshMs: 300000 } }
```

Serve the mirror on loopback only with a local-only IP whitelist. The server helper broadcasts display rows to connected mirror clients. Use a scope suitable for everyone who can see the screen. Set WUMODE_AGENDA_URL to the HTTPS Core origin plus `/feeds/agenda`. Set WUMODE_AGENDA_TOKEN_FILE to a service-readable file outside the web root with mode 0600. The matching `WUMODE_AGENDA_*` names remain accepted. The helper sends only times and titles to the display. Network failure clears the list. Test with `node --test integrations/magicmirror/agenda.test.mjs`.

To roll back, remove this module's configuration and environment variables and revoke its grant. Keep the existing photo and notice modules unchanged.

## WU-054 rehearsal

An isolated PostgreSQL-backed Core served a temporary test event over a loopback-only SSH tunnel. The real HA Remote Calendar integration returned the event after manual refresh in 0.22 seconds and was removed with zero matching entries left. The ephemeral test certificate used the isolated tunnel trust boundary. Use trusted TLS for production. A separate MagicMirror server on the Pi loaded its existing MMM-LocalPhotos and the new agenda module. Chromium found both stages and the expected title in 24.67 seconds including startup and a nine-second observation wait. This verifies rendering, not the physical screen or a permanent rollout.
