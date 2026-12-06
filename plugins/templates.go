package plugins

import (
	"embed"
	"html/template"
	"io/fs"
)

//go:embed */*.html
var templates embed.FS

func ParseTemplates(page *template.Template, filename, markup string) (*template.Template, error) {
	page.Funcs(template.FuncMap{"pluginContext": func(id string, data any) widgetContext { return widgetContext{ID: id, Page: data} }})
	if _, err := page.Parse(markup); err != nil {
		return nil, err
	}
	paths, err := fs.Glob(templates, "*/"+filename)
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		source, err := templates.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if _, err := page.New(path).Parse(string(source)); err != nil {
			return nil, err
		}
	}
	return parseDispatch(page, filename)
}
