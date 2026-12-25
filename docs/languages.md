# The status page in other languages

Visitors read the status page, and the page where they sign up for [news by email](visitor-emails.md), in the first language of their
browser that UptimeHub speaks:

| | | |
|---|---|---|
| English | French (Français) | Urdu (اردو) |
| German (Deutsch) | Portuguese (Português) | Japanese (日本語) |
| Spanish (Español) | Arabic (العربية) | Simplified Chinese (简体中文) |

Everybody else gets English. At the end of the page, visitors can choose another one, and their browser remembers it. Dates and
numbers look the way they do where the visitor is.

<img src="images/status-page-ur.png" alt="The status page in Urdu, from right to left" width="800">

**One language for everybody:** choose it under **Admin → Status page**, or [in the file](config-file.md):

```yaml
status_page:
  language: de   # en, de, es, fr, pt, ar, ur, ja or zh
```

## What is translated

- Everything that is part of the page, and what UptimeHub writes about an incident by itself, such as "Shop is experiencing issues".
- **Not what you write:** the names of services and groups, your own incidents and updates, and maintenance. They stay as they are.
- **Not yet:** the emails to visitors, the [copy of the page](status-page-copy.md), the feed, and the admin. They are in English.

## Does a sentence sound wrong?

Most of the translations haven't been read by somebody who grew up with the language. If you did, you can help with one line:
all of them are in [`frontend/src/lib/translations.ts`](../frontend/src/lib/translations.ts). Change it there and open a pull request, or
tell us in an [issue](https://github.com/stealthy-developer/UptimeHub/issues) what it should say.

**Another language** needs its texts in the same file, its name in
[`languages.ts`](../frontend/src/lib/languages.ts), and its code in `Languages` in
[`settings.go`](../master/internal/services/settings.go) and in [`openapi.yaml`](openapi.yaml). `npm test` in `frontend` says what is missing.
