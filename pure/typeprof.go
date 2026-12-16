package pure

import (
	"encoding/json"
	"os"
	"slices"
	"unsafe"
)

// TypeFeedback captures observed receiver classes and method targets per bytecode PC
// from warmed VM inline caches.
type TypeFeedback struct {
	Version int                           `json:"version"`
	Methods map[string]MethodTypeFeedback `json:"methods"`
}

// MethodTypeFeedback holds the per-site feedback for a single Ruby method body.
type MethodTypeFeedback struct {
	Sites []SiteTypeFeedback `json:"sites"`
}

// SiteTypeFeedback records the observed receiver class(es) and resolved target at one PC.
type SiteTypeFeedback struct {
	PC          int      `json:"pc"`
	Mid         string   `json:"mid"`
	RecvClasses []string `json:"recv_classes"`
	Owner       string   `json:"owner,omitempty"`
	Kind        string   `json:"kind,omitempty"`
}

// CollectMethodTypeFeedback extracts warmed call-site feedback from ir.code.
func (mrb *MrbState) CollectMethodTypeFeedback(ir *Irep) MethodTypeFeedback {
	var out MethodTypeFeedback
	cd := mrb.irepCode(ir)
	if cd == nil {
		return out
	}
	for pc, in := range cd.insns {
		op := in.op()
		x := in.x()
		if op == opWide {
			w := &cd.sc.wide[in.wideIdx()]
			op = w.op
			x = w.x
		}
		if x < 0 || int(x) >= len(cd.sites) {
			continue
		}
		if !isSendOp(op) && op != OpGETIDX && op != OpGETIDX0 &&
			op != OpEQ && op != OpLT && op != OpLE && op != OpGT && op != OpGE {
			continue
		}
		site := &cd.sites[x]
		if site.cls == nil {
			continue
		}
		var classes []string
		addClass := func(c *RClass) {
			if c == nil {
				return
			}
			name := mrb.ClassName(c)
			if name == "" || name[0] == '#' {
				return
			}
			if !slices.Contains(classes, name) {
				classes = append(classes, name)
			}
		}
		addClass(site.cls)
		if site.ext != nil {
			for i := uint8(0); i < site.ext.picLen; i++ {
				addClass(site.ext.pic[i].cls)
			}
		}
		if len(classes) == 0 {
			continue
		}
		kind := ""
		switch {
		case site.m.special == methodAttrReader:
			kind = "attr_reader"
		case site.m.Func != nil:
			kind = "go"
		case site.m.Proc != nil:
			kind = "irep"
		}
		owner := ""
		if site.owner != nil {
			owner = mrb.ClassName(site.owner)
		}
		out.Sites = append(out.Sites, SiteTypeFeedback{
			PC:          pc,
			Mid:         mrb.Name(site.mid),
			RecvClasses: classes,
			Owner:       owner,
			Kind:        kind,
		})
	}
	return out
}

// CollectAllTypeFeedback gathers warmed call-site feedback for all named Ruby
// instance and singleton methods in mrb.
func (mrb *MrbState) CollectAllTypeFeedback() TypeFeedback {
	tf := TypeFeedback{
		Version: 1,
		Methods: make(map[string]MethodTypeFeedback),
	}
	collectClass := func(prefix string, c *RClass) {
		if c == nil || c.mt == nil {
			return
		}
		c.mt.each(func(mid MrbSym, m Method) {
			if m.Proc == nil || mrb.irepCode(m.Proc.irep) == nil {
				return
			}
			fb := mrb.CollectMethodTypeFeedback(m.Proc.irep)
			if len(fb.Sites) == 0 {
				return
			}
			tf.Methods[prefix+mrb.Name(mid)] = fb
		})
	}
	for _, b := range mrb.objs {
		if b == nil || (b.tt != MrbTTClass && b.tt != MrbTTModule) {
			continue
		}
		c := (*RClass)(unsafe.Pointer(b))
		name := mrb.ClassName(c)
		if name == "" || name[0] == '#' {
			continue
		}
		collectClass(name+"#", c)
		if sc := c.Class(); sc != nil && sc.tt == MrbTTSClass {
			collectClass(name+".", sc)
		}
	}
	return tf
}

// DumpTypeFeedback writes warmed call-site feedback to path as JSON.
func (mrb *MrbState) DumpTypeFeedback(path string) error {
	tf := mrb.CollectAllTypeFeedback()
	data, err := json.MarshalIndent(tf, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
