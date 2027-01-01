# Documentation deployment

The repository workflow publishes this VitePress project to:

`https://kranz.justanorange.net/`

In the GitHub repository, set **Settings → Pages → Source** to **GitHub Actions**
and **Custom domain** to `kranz.justanorange.net`. The workflow reads the base
path from GitHub Pages before building VitePress. Pull requests build the site
without deploying it. Pushes to `main` deploy it.

GitHub Pages redirects legacy project links under
`https://kranz-org.github.io/kranz/` to the custom domain.

## Organization-root redirect

GitHub Pages serves `https://kranz-org.github.io/` from the special repository
`kranz-org/kranz-org.github.io`. That repository does not exist yet, so the main
Kranz repository cannot provide the root redirect by itself.

When the organization-root repository is created, add this `index.html` and
enable Pages from its default branch:

```html
<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <meta http-equiv="refresh" content="0; url=https://kranz.justanorange.net/">
    <link rel="canonical" href="https://kranz.justanorange.net/">
    <title>Kranz documentation</title>
    <script>
      location.replace('https://kranz.justanorange.net/' + location.search + location.hash)
    </script>
  </head>
  <body>
    <a href="https://kranz.justanorange.net/">Open Kranz documentation</a>
  </body>
</html>
```

The redirect preserves query parameters and the URL fragment. A project Pages
site cannot claim or redirect the organization-root URL.
