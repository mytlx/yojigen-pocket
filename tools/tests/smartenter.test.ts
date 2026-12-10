import { describe, expect, test } from "bun:test";
import { EditorState } from "@codemirror/state";
import { indentUnit } from "@codemirror/language";
import type { EditorView } from "@codemirror/view";
import { completeStatement, newLineAbove } from "../../extensions/editors/src/code/smartenter";

/** 用 | 标出光标，按一次快捷键，返回同样写法的结果。不建 DOM，只要 state 和 dispatch。 */
function press(src: string, run: (v: EditorView) => boolean, unit = "    ", times = 1) {
  const pos = src.indexOf("|");
  let state = EditorState.create({ doc: src.replace("|", ""), selection: { anchor: pos }, extensions: [indentUnit.of(unit)] });
  const view = {
    get state() {
      return state;
    },
    dispatch: (spec: Parameters<EditorState["update"]>[0]) => void (state = state.update(spec).state),
  } as unknown as EditorView;
  for (let i = 0; i < times; i++) expect(run(view)).toBe(true);
  const t = state.doc.toString();
  const head = state.selection.main.head;
  return `${t.slice(0, head)}|${t.slice(head)}`;
}
const complete = (lang: string, src: string, times = 1, unit?: string) => press(src, (v) => completeStatement(v, lang), unit, times);

describe("补全当前语句", () => {
  test("补分号，再按一次到下一行", () => {
    expect(complete("java", "    int a = fo|o()")).toBe("    int a = foo();|");
    expect(complete("java", "    int a = fo|o()", 2)).toBe("    int a = foo();\n    |");
    expect(complete("javascript", "i++|")).toBe("i++;|");
  });
  test("补括号和引号，行尾注释留在后面", () => {
    expect(complete("java", 'System.out.println("hi|')).toBe('System.out.println("hi");|');
    expect(complete("javascript", "foo(bar[1| // 说明")).toBe("foo(bar[1]);| // 说明");
  });
  test("分行写的参数不乱补", () => {
    expect(complete("javascript", "foo(|\n  a,\n)")).toBe("foo(\n|\n  a,\n)");
  });
  test("块：补大括号，光标进到里面", () => {
    expect(complete("java", "if (a > 1|)")).toBe("if (a > 1) {\n    |\n}");
    expect(complete("java", "if (a > 1|")).toBe("if (a > 1) {\n    |\n}");
    expect(complete("go", "\tfor i := range xs|", 1, "\t")).toBe("\tfor i := range xs {\n\t\t|\n\t}");
    expect(complete("c", "int main(void)|")).toBe("int main(void) {\n    |\n}");
    expect(complete("java", "public String name(int a) throws X|")).toBe("public String name(int a) throws X {\n    |\n}");
    expect(complete("rust", "fn main()|")).toBe("fn main() {\n    |\n}");
    expect(complete("javascript", "const f = (a) =>|", 1, "  ")).toBe("const f = (a) => {\n  |\n};");
    expect(complete("typescript", "class A|", 1, "  ")).toBe("class A {\n  |\n}");
  });
  test("条件还空着时光标停在圆括号里", () => {
    expect(complete("java", "if|")).toBe("if (|) {\n    \n}");
    expect(complete("java", "while (|)")).toBe("while (|) {\n    \n}");
  });
  test("已经有大括号：缺收尾才补", () => {
    expect(complete("java", "if (a) {|")).toBe("if (a) {\n    |\n}");
    expect(complete("java", "if (a) {|\n    b();\n}")).toBe("if (a) {\n    |\n    b();\n}");
  });
  test("不该加分号的地方不加", () => {
    expect(complete("c", "#include <stdio.h>|")).toBe("#include <stdio.h>\n|");
    expect(complete("java", "@Override|")).toBe("@Override\n|");
    expect(complete("java", "}|")).toBe("}\n|");
    expect(complete("go", "fmt.Println(1)|")).toBe("fmt.Println(1)\n|");
    expect(complete("javascript", "return foo(1)|")).toBe("return foo(1);|");
    expect(complete("json", '"a": 1|')).toBe('"a": 1\n|');
  });
  test("Python、Shell、Ruby、Lua 用各自的写法", () => {
    expect(complete("python", "if a > 1|")).toBe("if a > 1:\n    |");
    expect(complete("python", "def run|")).toBe("def run():\n    |");
    expect(complete("python", "print('x'|")).toBe("print('x')|");
    expect(complete("shell", "if [ -f a ]|", 1, "  ")).toBe("if [ -f a ]; then\n  |\nfi");
    expect(complete("shell", "for f in *|", 1, "  ")).toBe("for f in *; do\n  |\ndone");
    expect(complete("ruby", "def a|", 1, "  ")).toBe("def a\n  |\nend");
    expect(complete("lua", "if a|", 1, "  ")).toBe("if a then\n  |\nend");
  });
  test("SQL 写到一半不加分号", () => {
    expect(complete("sql", "select *|\nfrom t")).toBe("select *\n|\nfrom t");
    expect(complete("sql", "select 1 from t|")).toBe("select 1 from t;|");
  });
  test("CSS", () => {
    expect(complete("css", "  color: red|", 1, "  ")).toBe("  color: red;|");
    expect(complete("css", ".a .b|", 1, "  ")).toBe(".a .b {\n  |\n}");
  });
});

test("在上面另起一行", () => {
  expect(press("a\n    b|c", newLineAbove)).toBe("a\n    |\n    bc");
  expect(press("if (a) {\n}|", newLineAbove)).toBe("if (a) {\n    |\n}");
  expect(press("|a", newLineAbove)).toBe("|\na");
});
