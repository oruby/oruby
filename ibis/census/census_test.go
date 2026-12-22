package census

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oruby/oruby/pure"
)

const censusTestSource = `
class Post; end
class PostsController
  def index
    @posts = Post.where(status: "open").order(created_at: :desc).limit(params[:n])
    @dyn = Post.where(params[:q])
    @sorted = Post.order(params[:sort])
    @root = @scope.where(id: 1)
    @c = current_user.comments.where(read: false).count
    sql = "id = #{params[:id]}"
    @i = Post.where(sql)
    redirect_to post_path(@post)
    redirect_to @post
    t(".title")
    t(params[:k])
    render "show"
    render @post
    content_tag(:div, "x", class: "a")
    content_tag(:div, "x", class: @c)
    Post.published.order(:id).to_a
    @br = Post.where(channel: (@chan || @channels))
    @two = Post.where(@chan ? { channel: @chan } : nil)
    @h = (@data || {}).merge("a" => 1)
    render "shared/header", title: @folder&.name
    @u = Post.find_by("LOWER(email) = ?", @email)
    @b = base_posts.order(:id).to_a
  end
  def base_posts
    Post.where(active: true)
  end
  def filtered
    scope = Post.all
    scope = scope.where(a: 1) if @x
    scope.order(:id).to_a
    Post.where(a: 1).pluck(Arel.sql("COUNT(*)"))
    Post.where(b: 2).exists?(@id)
    preload(@doc)
  end
  def preload(d)
    d
  end
  def list_view
    @posts.each { |p| p }
    @root.to_a
  end
end
class Post
  def self.recent
    where(created: true).order(:id)
  end
end
`

func compileMethods(t *testing.T, src string, want [][3]string) *Input {
	t.Helper()
	orubyc := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	vm := pure.MrbOpen()
	defer vm.Close()
	sub := pure.NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	vm.SetEvalCompiler(sub)
	if _, err := vm.EvalString(src, "census_test.rb", 1, vm.TopSelf(), nil); err != nil {
		t.Fatalf("EvalString: %v", err)
	}
	in := &Input{Bodies: map[string]string{}}
	for i, w := range want {
		cls := vm.ClassGet(w[0])
		if cls == nil {
			t.Fatalf("missing class %s", w[0])
		}
		singleton := w[2] == "singleton"
		target := cls
		if singleton {
			sc, err := vm.SingletonClass(cls.Value())
			if err != nil {
				t.Fatal(err)
			}
			target = sc
		}
		m, owner := vm.FindMethod(target, vm.Intern(w[1]))
		if owner == nil || m.Proc == nil || m.Proc.Irep() == nil {
			t.Fatalf("missing Ruby method %s#%s", w[0], w[1])
		}
		key := string(rune('a' + i))
		in.Bodies[key] = base64.StdEncoding.EncodeToString(pure.DumpIrep(vm, m.Proc.Irep(), pure.DumpDebugInfo, ""))
		in.Methods = append(in.Methods, Method{Kind: "method", Owner: w[0], Name: w[1], Singleton: singleton,
			File: "app/" + strings.ToLower(w[0]) + ".rb", Body: key})
	}
	return in
}

func TestCensusClassifiesSites(t *testing.T) {
	in := compileMethods(t, censusTestSource, [][3]string{
		{"PostsController", "index", ""},
		{"PostsController", "base_posts", ""},
		{"PostsController", "filtered", ""},
		{"PostsController", "preload", ""},
		{"PostsController", "list_view", ""},
		{"Post", "recent", "singleton"},
	})
	in.Models = []Model{
		{Name: "Post", Scopes: []string{"published"}},
		{Name: "User", Associations: []Association{{Name: "comments", Macro: "has_many", ClassName: "Comment"}}},
	}
	in.RouteHelpers = []string{"post_path", "post_url"}
	rep := Run(in)
	got := map[string]Counts{}
	for _, s := range rep.Idioms {
		got[s.Idiom] = s.Counts
	}
	want := map[string]Counts{
		// static: where.order.limit, comments.where.count, published.order.to_a, self.where.order,
		// where(k: (a || b)), where(c ? {k: v} : nil); dynamic: where(params), order(params),
		// where(sql); root-dynamic: @scope.where; Hash#merge is no query
		// + find_by(sql, bind), base_posts (its own chain) and base_posts.order.to_a
		// + filtered: Post.all.where (through the local), scope.order.to_a,
		// pluck(Arel.sql(literal)), exists?(id); preload is the app's own method
		// + list_view: @posts.each (the controller assigns @posts a Post relation);
		// @root.to_a is no site (@root's root is unknown)
		IdQuery:  {Static: 14, RootDynamic: 1, Dynamic: 3},
		IdURL:    {Static: 1},
		IdURLObj: {PerClass: 1},
		IdI18n:   {Static: 1, Dynamic: 1},
		IdRender: {Static: 2, PerClass: 1},
		IdTag:    {Static: 1, PerClass: 1},
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: got %+v, want %+v", id, got[id], w)
		}
	}
	if testing.Verbose() {
		for _, h := range rep.Samples[IdQuery] {
			t.Logf("%s %s %s %s", h.Where, h.Call, h.Status, h.Reason)
		}
	}
	if got[IdAssoc].Total() != 0 {
		t.Errorf("association read that starts a chain counted separately: %+v", got[IdAssoc])
	}
	var b strings.Builder
	rep.WriteText(&b)
	if !strings.Contains(b.String(), "interpolated SQL string") {
		t.Errorf("missing dynamic reason in report:\n%s", b.String())
	}
}
