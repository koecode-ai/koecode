# Alert delivery

The engine tracks pending permissions, questions and other events that
need attention. It sends an alert over live connections. A phone with a
valid push permit can also receive it through APNs or FCM. Deduplicate
by alert ID so the same event appears once.

Answering on one device resolves the event for the others. Handle
withdrawals even if the original alert has yet to arrive. Before acting
on a notification, check that the request is still pending.

If live alerts work but background alerts fail, check OS notification
permissions and registration for that engine. The device obtains the
permit and passes it to the engine in `device.register_push`. See
[push results and retries](../../docs/push.md) and the
[relay client](../internal/pushrelay/).
