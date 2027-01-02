#!/usr/bin/env python3
"""Python AST Parser for cool-agent-go knowledge system.

Usage: python python_parser.py <file_path> [module_path] [extract_imports]
Output: JSON with nodes and edges to stdout.
"""
# 解析 Python 抽象语法树，按上述命令传入文件、模块路径和导入提取选项，将节点与边以 JSON 输出到标准输出。
import ast
import json
import sys
from typing import List, Dict, Any, Optional, Tuple

if not hasattr(ast, "unparse"):
    raise RuntimeError("Python 3.9+ is required because the parser uses ast.unparse")


class PythonASTParser(ast.NodeVisitor):
    """Python AST parser that extracts code entities and relationships."""
    # 从 Python 抽象语法树提取代码实体及其关系。

    def __init__(self, file_path: str, module_path: str, source_lines: List[str], extract_imports: bool = True):
        self.file_path = file_path
        self.module_path = module_path
        self.source_lines = source_lines
        self.extract_imports = extract_imports
        self.nodes: List[Dict] = []
        self.edges: List[Dict] = []
        self.current_class: Optional[str] = None
        self.current_function: Optional[str] = None
        self.import_map: Dict[str, str] = {}
        self.imports: List[str] = []
        self.chunk_index = 0
        self.instance_type_map: Dict[str, str] = {}

    def _get_code_with_comments(self, node) -> Tuple[str, int]:
        """Extract source code including preceding comments and decorators."""
        # 提取源码及其前置注释和装饰器。
        start_line = node.lineno
        if hasattr(node, 'decorator_list') and node.decorator_list:
            start_line = node.decorator_list[0].lineno

        comment_start = start_line
        for i in range(start_line - 2, max(0, start_line - 12), -1):
            if i < len(self.source_lines):
                line = self.source_lines[i].strip()
                if line.startswith('#'):
                    comment_start = i + 1
                elif line == '':
                    if comment_start == start_line:
                        break
                else:
                    break

        end_line = node.end_lineno or node.lineno
        actual_start = comment_start - 1
        actual_end = end_line

        if actual_start < 0:
            actual_start = 0
        if actual_end > len(self.source_lines):
            actual_end = len(self.source_lines)

        return '\n'.join(self.source_lines[actual_start:actual_end]), comment_start

    def _build_class_skeleton(self, node: ast.ClassDef) -> str:
        """Build skeleton: declaration + docstring + class vars + method signatures."""
        # 由声明、文档字符串、类变量和方法签名构建代码骨架。
        lines = []

        for d in node.decorator_list:
            lines.append("@{}".format(ast.unparse(d)))

        bases = [ast.unparse(b) for b in node.bases]
        keywords = [ast.unparse(k) for k in node.keywords]
        all_args = bases + keywords
        decl = "class {}".format(node.name)
        if all_args:
            decl += "({})".format(", ".join(all_args))
        decl += ":"
        lines.append(decl)

        has_content = False
        for i, child in enumerate(node.body):
            if (i == 0 and isinstance(child, ast.Expr)
                    and isinstance(getattr(child, 'value', None), ast.Constant)
                    and isinstance(child.value.value, str)):
                lines.append('    """{}"""'.format(child.value.value))
                has_content = True
                continue

            if isinstance(child, (ast.Assign, ast.AnnAssign)):
                lines.append("    {}".format(ast.unparse(child)))
                has_content = True
            elif isinstance(child, (ast.FunctionDef, ast.AsyncFunctionDef)):
                for d in child.decorator_list:
                    lines.append("    @{}".format(ast.unparse(d)))
                params = self._build_func_params(child.args)
                returns = " -> {}".format(ast.unparse(child.returns)) if child.returns else ""
                async_prefix = "async " if isinstance(child, ast.AsyncFunctionDef) else ""
                lines.append("    {}def {}({}){}: ...".format(
                    async_prefix, child.name, params, returns))
                has_content = True

        if not has_content:
            lines.append("    pass")

        return "\n".join(lines)

    def _build_func_params(self, args: ast.arguments) -> str:
        """Build full parameter list string from ast.arguments."""
        # 从参数节点构建完整的参数列表字符串。
        parts = []
        positional_args = args.posonlyargs + args.args
        defaults_offset = len(positional_args) - len(args.defaults)

        for i, arg in enumerate(positional_args):
            param = arg.arg
            if arg.annotation:
                param += ": {}".format(ast.unparse(arg.annotation))
            if i >= defaults_offset:
                param += "={}".format(ast.unparse(args.defaults[i - defaults_offset]))
            parts.append(param)
            if args.posonlyargs and i == len(args.posonlyargs) - 1:
                parts.append("/")

        if args.vararg:
            param = "*{}".format(args.vararg.arg)
            if args.vararg.annotation:
                param += ": {}".format(ast.unparse(args.vararg.annotation))
            parts.append(param)
        elif args.kwonlyargs:
            parts.append("*")

        for i, arg in enumerate(args.kwonlyargs):
            param = arg.arg
            if arg.annotation:
                param += ": {}".format(ast.unparse(arg.annotation))
            if i < len(args.kw_defaults) and args.kw_defaults[i] is not None:
                param += "={}".format(ast.unparse(args.kw_defaults[i]))
            parts.append(param)

        if args.kwarg:
            param = "**{}".format(args.kwarg.arg)
            if args.kwarg.annotation:
                param += ": {}".format(ast.unparse(args.kwarg.annotation))
            parts.append(param)

        return ", ".join(parts)

    def visit_Import(self, node: ast.Import):
        """Handle: import foo, import foo as bar"""
        # 处理普通导入及带别名的导入。
        for alias in node.names:
            local_name = alias.asname or alias.name
            self.import_map[local_name] = alias.name
            # Keep the imports list for node metadata, but do not emit IMPORTS
            # edges: their targets are external modules without parsed nodes,
            # which would create dangling graph vertices. This aligns with the
            # Go reader, which also does not emit IMPORTS edges.
            # 保留导入列表作为节点元数据，但与 Go 读取器一样不生成导入边，避免未解析的外部模块形成悬空顶点。
            if self.extract_imports:
                self.imports.append(alias.name)

    def visit_ImportFrom(self, node: ast.ImportFrom):
        """Handle: from foo import bar, from foo import bar as baz"""
        # 处理从模块导入名称及设置别名的语句。
        module = node.module or ""
        for alias in node.names:
            if alias.name == "*":
                import_target = module
            else:
                import_target = "{}.{}".format(module, alias.name) if module else alias.name
            local_name = alias.asname or alias.name
            self.import_map[local_name] = import_target
            # Keep the imports list for node metadata, but do not emit IMPORTS
            # edges (see visit_Import for rationale).
            # 仅记录导入元数据，不生成导入边，原因见普通导入处理逻辑。
            if self.extract_imports:
                self.imports.append(import_target)

    def visit_ClassDef(self, node: ast.ClassDef):
        """Extract class definition."""
        # 提取类定义。
        bases = [ast.unparse(b) for b in node.bases]
        is_interface = any(self._short_type_name(b) in ("Protocol", "ABC") for b in bases)
        entity_type = "Interface" if is_interface else "Class"
        signature = "class {}".format(node.name)
        if bases:
            signature += "({})".format(", ".join(bases))

        _, line_start = self._get_code_with_comments(node)
        code = self._build_class_skeleton(node)

        node_id = "{}.{}".format(self.module_path, node.name)
        self.nodes.append({
            "id": node_id,
            "name": node.name,
            "full_name": node_id,
            "type": entity_type,
            "package": self.module_path,
            "imports": self.imports,
            "signature": signature,
            "comment": ast.get_docstring(node) or "",
            "code": code,
            "file_path": self.file_path,
            "line_start": line_start,
            "line_end": node.end_lineno or node.lineno,
            "metadata": {
                "exported": not node.name.startswith("_"),
                "code_chunk_index": self.chunk_index,
            }
        })
        self.chunk_index += 1

        for base in node.bases:
            base_name = self._strip_generic(ast.unparse(base))
            resolved = self._resolve_symbol(base_name)
            rel_type = "IMPLEMENTS" if self._short_type_name(base_name) in ("Protocol", "ABC") else "INHERITS"
            self.edges.append({"from_id": node_id, "to_id": resolved, "type": rel_type})

        old_class = self.current_class
        old_instance_map = self.instance_type_map
        self.current_class = node.name
        self.instance_type_map = self._build_instance_type_map(node)
        self.generic_visit(node)
        self.current_class = old_class
        self.instance_type_map = old_instance_map

    def visit_FunctionDef(self, node: ast.FunctionDef):
        self._visit_function(node, is_async=False)

    def visit_AsyncFunctionDef(self, node: ast.AsyncFunctionDef):
        self._visit_function(node, is_async=True)

    def _visit_function(self, node, is_async: bool):
        """Extract function/method definition."""
        # 提取函数或方法定义。
        is_method = self.current_class is not None
        entity_type = "Method" if is_method else "Function"

        params = self._build_func_params(node.args)
        returns = " -> {}".format(ast.unparse(node.returns)) if node.returns else ""
        async_prefix = "async " if is_async else ""
        signature = "{}def {}({}){}".format(async_prefix, node.name, params, returns)

        if is_method:
            node_id = "{}.{}.{}".format(self.module_path, self.current_class, node.name)
        else:
            node_id = "{}.{}".format(self.module_path, node.name)

        code, line_start = self._get_code_with_comments(node)

        self.nodes.append({
            "id": node_id,
            "name": node.name,
            "full_name": node_id,
            "type": entity_type,
            "package": self.module_path,
            "imports": self.imports,
            "signature": signature,
            "comment": ast.get_docstring(node) or "",
            "code": code,
            "file_path": self.file_path,
            "line_start": line_start,
            "line_end": node.end_lineno or node.lineno,
            "metadata": {
                "exported": not node.name.startswith("_"),
                "code_chunk_index": self.chunk_index,
            }
        })
        self.chunk_index += 1

        if is_method:
            class_id = "{}.{}".format(self.module_path, self.current_class)
            self.edges.append({"from_id": class_id, "to_id": node_id, "type": "METHOD"})

        old_function = self.current_function
        self.current_function = node_id
        self.generic_visit(node)
        self.current_function = old_function

    def visit_Call(self, node: ast.Call):
        """Extract function call relationships."""
        # 提取函数调用关系。
        if self.current_function:
            resolved = self._resolve_call(node)
            if resolved:
                self.edges.append({
                    "from_id": self.current_function,
                    "to_id": resolved,
                    "type": "CALLS"
                })
        self.generic_visit(node)

    def visit_Assign(self, node: ast.Assign):
        """Extract module-level variable assignments."""
        # 提取模块级变量赋值。
        if self.current_class is None and self.current_function is None:
            for target in node.targets:
                if isinstance(target, ast.Name):
                    node_id = "{}.{}".format(self.module_path, target.id)
                    code, line_start = self._get_code_with_comments(node)
                    self.nodes.append({
                        "id": node_id,
                        "name": target.id,
                        "full_name": node_id,
                        "type": "Variable",
                        "package": self.module_path,
                        "imports": self.imports,
                        "signature": "{} = ...".format(target.id),
                        "comment": "",
                        "code": code,
                        "file_path": self.file_path,
                        "line_start": line_start,
                        "line_end": node.end_lineno or node.lineno,
                        "metadata": {
                            "exported": not target.id.startswith("_"),
                            "code_chunk_index": self.chunk_index,
                        }
                    })
                    self.chunk_index += 1
        self.generic_visit(node)

    def visit_AnnAssign(self, node: ast.AnnAssign):
        """Extract annotated assignments: x: int = 1"""
        # 提取带类型注解的赋值。
        if self.current_class is None and self.current_function is None:
            if isinstance(node.target, ast.Name):
                node_id = "{}.{}".format(self.module_path, node.target.id)
                type_ann = ast.unparse(node.annotation) if node.annotation else ""
                code, line_start = self._get_code_with_comments(node)
                self.nodes.append({
                    "id": node_id,
                    "name": node.target.id,
                    "full_name": node_id,
                    "type": "Variable",
                    "package": self.module_path,
                    "imports": self.imports,
                    "signature": "{}: {}".format(node.target.id, type_ann),
                    "comment": "",
                    "code": code,
                    "file_path": self.file_path,
                    "line_start": line_start,
                    "line_end": node.end_lineno or node.lineno,
                    "metadata": {
                        "exported": not node.target.id.startswith("_"),
                        "code_chunk_index": self.chunk_index,
                    }
                })
                self.chunk_index += 1
        self.generic_visit(node)

    def _resolve_call(self, node: ast.Call) -> Optional[str]:
        """Resolve a call expression to a fully qualified callee ID."""
        # 将调用表达式解析为被调用方的全限定标识。
        # Pattern: self.attr.method() — use instance_type_map to resolve type
        # 调用实例属性的方法时，通过实例类型映射解析属性类型。
        if (isinstance(node.func, ast.Attribute) and
                isinstance(node.func.value, ast.Attribute) and
                isinstance(node.func.value.value, ast.Name) and
                node.func.value.value.id == "self" and
                self.current_class):
            attr_name = node.func.value.attr
            method_name = node.func.attr
            if attr_name in self.instance_type_map:
                type_name = self.instance_type_map[attr_name]
                resolved_type = self._resolve_symbol(type_name)
                return "{}.{}".format(resolved_type, method_name)

        # Fallback to original logic
        # 回退到原有解析逻辑。
        callee = self._get_call_target(node)
        if callee and not self._is_builtin(callee):
            return self._resolve_symbol(callee)
        return None

    def _build_instance_type_map(self, class_node: ast.ClassDef) -> Dict[str, str]:
        """Build self.attr -> type mapping from __init__ and class body."""
        # 从构造方法和类体中建立实例属性到类型的映射。
        type_map: Dict[str, str] = {}
        init_method = None
        for item in class_node.body:
            if isinstance(item, (ast.FunctionDef, ast.AsyncFunctionDef)) and item.name == "__init__":
                init_method = item
                break
        if init_method is None:
            return type_map

        # Build param -> type from annotations
        # 根据注解建立参数到类型的映射。
        param_types: Dict[str, str] = {}
        for arg in init_method.args.args:
            if arg.arg == "self":
                continue
            if arg.annotation:
                ann = ast.unparse(arg.annotation)
                ann = self._unwrap_optional(ann)
                param_types[arg.arg] = ann

        # Walk __init__ body for self.x = ... assignments
        # 遍历构造方法，查找实例属性赋值。
        for stmt in ast.walk(init_method):
            if not isinstance(stmt, ast.Assign):
                continue
            for target in stmt.targets:
                if not (isinstance(target, ast.Attribute) and
                        isinstance(target.value, ast.Name) and
                        target.value.id == "self"):
                    continue
                attr_name = target.attr
                # Priority 1: self.x = ClassName(...)
                # 优先识别通过构造调用直接赋值的类型。
                if isinstance(stmt.value, ast.Call):
                    call_func = stmt.value.func
                    if isinstance(call_func, ast.Name):
                        type_map[attr_name] = call_func.id
                    elif isinstance(call_func, ast.Attribute):
                        type_map[attr_name] = ast.unparse(call_func)
                # Priority 2: self.x = param (where param has annotation)
                # 其次从赋给实例属性的参数注解推断类型。
                elif isinstance(stmt.value, ast.Name) and stmt.value.id in param_types:
                    if attr_name not in type_map:
                        type_map[attr_name] = param_types[stmt.value.id]
        return type_map

    @staticmethod
    def _unwrap_optional(ann: str) -> str:
        """Unwrap Optional[X] or X | None to the inner type X."""
        # 从可选类型或与 None 的联合类型中提取内部类型。
        optional_marker = "Optional["
        optional_pos = ann.rfind(optional_marker)
        if optional_pos >= 0 and ann.endswith("]"):
            prefix = ann[:optional_pos]
            if prefix == "" or prefix.endswith("."):
                return ann[optional_pos + len(optional_marker):-1]
        if " | None" in ann:
            return ann.replace(" | None", "").strip()
        if "None | " in ann:
            return ann.replace("None | ", "").strip()
        return ann

    @staticmethod
    def _strip_generic(name: str) -> str:
        """Strip generic parameters from a type name."""
        # 移除类型名中的泛型参数。
        return name.split("[", 1)[0].strip()

    @classmethod
    def _short_type_name(cls, name: str) -> str:
        """Return the unqualified type name without generic parameters."""
        # 返回不含限定路径和泛型参数的类型名。
        return cls._strip_generic(name).rsplit(".", 1)[-1]

    def _get_call_target(self, node: ast.Call) -> Optional[str]:
        """Get the call target name."""
        # 获取调用目标的名称。
        if isinstance(node.func, ast.Name):
            return node.func.id
        elif isinstance(node.func, ast.Attribute):
            if isinstance(node.func.value, ast.Name):
                return "{}.{}".format(node.func.value.id, node.func.attr)
            return node.func.attr
        return None

    def _resolve_symbol(self, name: str) -> str:
        """Resolve a symbol using import_map."""
        # 通过导入映射解析符号。
        if "." in name:
            parts = name.split(".", 1)
            if parts[0] in self.import_map:
                return "{}.{}".format(self.import_map[parts[0]], parts[1])
        if name in self.import_map:
            return self.import_map[name]
        return name

    def _is_builtin(self, name: str) -> bool:
        """Check if name is a Python builtin."""
        # 检查名称是否为 Python 内置名称。
        builtins = {
            "len", "range", "print", "str", "int", "float", "bool", "list",
            "dict", "set", "tuple", "type", "isinstance", "issubclass",
            "hasattr", "getattr", "setattr", "delattr", "callable", "iter",
            "next", "enumerate", "zip", "map", "filter", "sorted", "reversed",
            "min", "max", "sum", "abs", "round", "open", "repr", "id", "hash",
            "super", "object", "classmethod", "staticmethod", "property",
        }
        return name.split(".")[0] in builtins


def parse_file(file_path: str, module_path: str, extract_imports: bool = True) -> Dict[str, Any]:
    """Parse a Python file and return nodes and edges."""
    # 解析 Python 文件并返回节点和边。
    with open(file_path, "r", encoding="utf-8") as f:
        source = f.read()

    source_lines = source.splitlines()
    tree = ast.parse(source, filename=file_path)
    parser = PythonASTParser(file_path, module_path, source_lines, extract_imports)
    parser.visit(tree)

    return {
        "nodes": parser.nodes,
        "edges": parser.edges,
    }


if __name__ == "__main__":
    if len(sys.argv) < 2:
        print("Usage: python python_parser.py <file_path> [module_path] [extract_imports]", file=sys.stderr)
        sys.exit(1)
    file_path = sys.argv[1]
    module_path = sys.argv[2] if len(sys.argv) > 2 else ""
    extract_imports = True
    if len(sys.argv) > 3:
        extract_imports = sys.argv[3].lower() not in ("false", "0", "no")
    result = parse_file(file_path, module_path, extract_imports)
    print(json.dumps(result, ensure_ascii=False))
