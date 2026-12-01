# Pack: http-api

Use when: the project exposes an HTTP API.

## Rules

- H-1. Handlers are thin: decode, validate, call the use case, encode.
- H-2. Limit the request body size, the number of items in a list and the
  length of free text.
- H-3. Reject malformed input with `400`. Reject a well-formed request that
  breaks a business rule with the status the brief names for it.
- H-4. Every response has the same content type. Errors have one shape.
- H-5. Map domain errors to status codes in one place.
- H-6. Never send internal error text (queries, driver messages, stack traces)
  to the client. Log it, return a generic message.
- H-7. Set server timeouts for reading and writing. Shut down gracefully on
  termination signals.
- H-8. The service is stateless between requests. Any instance can serve any
  request.
- H-9. User-supplied text shown in a web page goes in as text, never as HTML.
- H-10. Each endpoint has a test for the success path and for each rejection.
- H-11. Identifiers taken from a request are checked for format and length and
  normalized before they reach storage.
