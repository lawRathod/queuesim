{{- /* Hextra's Markdown copy of a page, with each spec shortcode replaced by the spec file it shows, so readers of the .md see the JSON. */ -}}
{{- $body := .RawContent -}}
{{- range $call := findRE `\{\{<\s*spec\s+"[^"]+"\s*>\}\}` $body -}}
  {{- $name := replaceRE `.*"([^"]+)".*` "$1" $call -}}
  {{- with resources.Get (printf "specs/%s.json" $name) -}}
    {{- $body = replace $body $call (printf "```json\n%s\n```" (trim .Content "\n")) -}}
  {{- end -}}
{{- end -}}
{{- .Title | replaceRE "\n" " " | printf "# %s" }}
{{ $body }}
