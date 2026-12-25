# Languages for visitors

Visitors read the status page, its [copy](status-page-copy.md), and the page where they sign up for [news by email](visitor-emails.md) in the
first language of their browser that UptimeHub speaks:

| | | |
|---|---|---|
| English | French (Français) | Urdu (اردو) |
| German (Deutsch) | Portuguese (Português) | Japanese (日本語) |
| Spanish (Español) | Arabic (العربية) | Simplified Chinese (简体中文) |

Everybody else gets English. At the end of the page, visitors can choose another one, and their browser remembers it. Dates and
numbers look the way they do where the visitor is.

**The emails** are in the language that the page had when the visitor signed up. Who signed up before version 1.3 gets them in English. To
change the language, stop the emails and sign up again.

<img src="images/status-page-ur.png" alt="The status page in Urdu, from right to left" width="800">

**One language for everybody:** choose it under **Admin → Status page**, or [in the file](config-file.md):

```yaml
status_page:
  language: de   # en, de, es, fr, pt, ar, ur, ja or zh
```

## What is translated

- Everything that is part of the page, and what UptimeHub writes about an incident by itself, such as "Shop is experiencing issues".
- **Not what you write:** the names of services and groups, your own incidents and updates, and maintenance. They stay as they are.
- **Not yet:** the feed and the admin. They are in English, and so are the alerts to your team.

## Does a sentence sound wrong?

The translations haven't been read by anybody who grew up with the languages. If you did, you can help with one line.
Those of the pages are in [`frontend/src/lib/translations.ts`](../frontend/src/lib/translations.ts), and those of the emails and the copy in
[`master/internal/languages/texts`](../master/internal/languages/texts), with one file for each language. Change it there and open a pull request, or
tell us in an [issue](https://github.com/stealthy-developer/UptimeHub/issues) what it should say.

**Another language** needs its texts in both places, its name in
[`languages.ts`](../frontend/src/lib/languages.ts), and its code in `Languages` in
[`settings.go`](../master/internal/services/settings.go) and in [`openapi.yaml`](openapi.yaml). `npm test` in `frontend` and `go test ./...` in `master` say what is missing.
