package harness

import (
	"cmp"
	"math"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Omp's ask tool sends a complete HTML form. Read the named fields and their
// labels as data only. Omp owns hidden values and final form validation.
func ompForm(source string) []formField {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return nil
	}
	var form *html.Node
	labels := map[string]string{}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "form":
			if form != nil {
				return nil
			}
			form = n
		case "label":
			if id := attrs(n)["for"]; id != "" {
				labels[id] = nodeLabel(n)
			}
		}
	}
	if form == nil {
		return nil
	}
	var fields []formField
	groups := map[string]int{}
	var heading string
	for n := range form.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "h1", "h2", "h3", "h4", "p":
			heading = nodeLabel(n)
			continue
		case "input", "textarea", "select":
		default:
			continue
		}
		a := attrs(n)
		name, kind := a["name"], strings.ToLower(a["type"])
		if name == "" || a.has("disabled") || kind == "hidden" || kind == "submit" || kind == "reset" || kind == "button" {
			continue
		}
		if kind == "password" || kind == "file" {
			return nil
		}
		label, legend := labels[a["id"]], ""
		for parent := range n.Ancestors() {
			if parent.Data == "label" && label == "" {
				label = nodeLabel(parent)
			}
			if parent.Data == "fieldset" {
				for child := range parent.ChildNodes() {
					if child.Data == "legend" {
						legend = nodeLabel(child)
						break
					}
				}
				break
			}
		}
		label = cmp.Or(label, a["aria-label"], a["title"])
		if kind == "checkbox" || kind == "radio" {
			index, ok := groups[name]
			if !ok {
				index = len(fields)
				groups[name] = index
				fields = append(fields, formField{name: name, kind: kind})
				fields[index].Text = cmp.Or(legend, heading, name)
				fields[index].Optional = true
				fields[index].Multiple = kind == "checkbox"
			}
			f := &fields[index]
			if f.kind != kind {
				return nil
			}
			f.Optional = f.Optional && !a.has("required")
			value, present := a["value"]
			if !present {
				value = "on"
			}
			f.option(cmp.Or(label, a["value"], name), value, a.has("checked"))
			continue
		}
		f := formField{name: name, kind: kind}
		f.Text = cmp.Or(label, legend, heading, name)
		if legend != "" && legend != f.Text {
			f.Header = legend
		}
		f.Optional, f.Placeholder = !a.has("required"), a["placeholder"]
		switch n.Data {
		case "select":
			f.Multiple = a.has("multiple")
			for opt := range n.Descendants() {
				if opt.Type != html.ElementNode || opt.Data != "option" {
					continue
				}
				o := attrs(opt)
				if o.has("disabled") {
					continue
				}
				text := nodeLabel(opt)
				value, present := o["value"]
				if !present {
					value = text
				}
				f.option(cmp.Or(o["label"], text), value, o.has("selected"))
			}
			if len(f.Options) == 0 {
				return nil
			}
			if !f.Multiple && len(f.Selected) == 0 {
				f.Selected = []int{0}
			}
		default:
			f.Prefill = a["value"]
			if n.Data == "textarea" && n.FirstChild != nil {
				f.Prefill = n.FirstChild.Data
			}
			if kind == "range" || kind == "number" {
				f.Number, f.Min, f.Max = "number", a.number("min"), a.number("max")
			} else {
				f.Min, f.Max = a.number("minlength"), a.number("maxlength")
			}
		}
		fields = append(fields, f)
	}
	for i := range fields {
		f := &fields[i]
		if len(f.Options) > 1 {
			if f.kind == "checkbox" || f.kind == "radio" {
				f.AllowOther = true
				for _, o := range f.Options {
					if strings.HasPrefix(strings.ToLower(o.Label), "other") {
						f.AllowOther = false
					}
				}
			}
			if f.Multiple {
				f.kind = "array"
			}
		}
	}
	return fields
}

type attributes map[string]string

func attrs(n *html.Node) attributes {
	a := attributes{}
	for _, attr := range n.Attr {
		a[attr.Key] = attr.Val
	}
	return a
}

func (a attributes) has(key string) bool {
	_, ok := a[key]
	return ok
}

func (a attributes) number(key string) *float64 {
	if v, err := strconv.ParseFloat(a[key], 64); err == nil && !math.IsInf(v, 0) && !math.IsNaN(v) {
		return &v
	}
	return nil
}

func nodeLabel(n *html.Node) string {
	var words []string
	for child := range n.Descendants() {
		if child.Type == html.TextNode {
			switch child.Parent.Data {
			case "script", "style", "textarea", "option":
				if n != child.Parent {
					continue
				}
			}
			words = append(words, strings.Fields(child.Data)...)
		}
	}
	return strings.Join(words, " ")
}
