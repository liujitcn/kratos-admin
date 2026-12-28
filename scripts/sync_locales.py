#!/usr/bin/env python3
"""同步后端与三个前端 workspace 的语言包清单和注册产物。"""

from __future__ import annotations

import argparse
import json
import re
import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
DEFAULT_LOCALE = "zh-CN"
LANGUAGE_LABEL_PREFIX = "common.language."

def discover_locale_directories() -> dict[str, Path]:
    """发现后端、Core 以及所有前端业务模块的语言目录。"""
    directories = {
        "backend": ROOT / "backend/internal/i18n/assets",
        "admin-core": ROOT / "frontend/admin/packages/core/src/locales",
        "uni-core": ROOT / "frontend/uni-app/packages/core/src/locales",
        "taro-core": ROOT / "frontend/taro-app/packages/core/src/locales",
    }
    for terminal, workspace in (("admin", "admin"), ("uni", "uni-app"), ("taro", "taro-app")):
        modules_root = ROOT / f"frontend/{workspace}/packages/modules"
        for path in sorted(modules_root.glob("*/src/locales")):
            if path.is_dir():
                module_name = path.parent.parent.name
                directories[f"{terminal}-{module_name}"] = path
    return directories


def discover_frontend_generated_files(locale_directories: dict[str, Path]) -> dict[str, Path]:
    """根据已发现的前端语言目录定位生成的注册文件。"""
    return {
        name: directory / "generated.ts"
        for name, directory in locale_directories.items()
        if name != "backend"
    }


LOCALE_DIRECTORIES = discover_locale_directories()
FRONTEND_GENERATED_FILES = discover_frontend_generated_files(LOCALE_DIRECTORIES)

CODEGEN_MESSAGE_PREFIX = "system.code.gen."
COMMON_MESSAGE_PREFIX = "common."
DAYJS_LOCALE_DIRECTORY = ROOT / "frontend/admin/packages/core/node_modules/dayjs/locale"
ELEMENT_LOCALE_DIRECTORY = ROOT / "frontend/admin/packages/core/node_modules/element-plus/es/locale/lang"
LOCALE_CODE_PATTERN = re.compile(r"^[A-Za-z]{2,3}(?:-[A-Za-z0-9]{2,8})*$")


class DuplicateJSONKeyError(ValueError):
    """表示 JSON 对象包含重复键。"""


def reject_duplicate_json_keys(pairs: list[tuple[str, object]]) -> dict[str, object]:
    """解析 JSON 对象时拒绝重复键，避免后定义静默覆盖前定义。"""
    messages: dict[str, object] = {}
    for key, value in pairs:
        if key in messages:
            raise DuplicateJSONKeyError(f"重复 JSON 键: {key}")
        messages[key] = value
    return messages


def locale_files(directory: Path) -> dict[str, Path]:
    files = {
        path.stem: path
        for path in directory.glob("*.json")
    }
    if not files:
        raise ValueError(f"语言目录为空: {directory}")
    for locale, path in files.items():
        if not LOCALE_CODE_PATTERN.fullmatch(locale):
            raise ValueError(f"语言文件名不是 BCP 47 代码: {path}")
        try:
            json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=reject_duplicate_json_keys)
        except (json.JSONDecodeError, DuplicateJSONKeyError) as error:
            raise ValueError(f"解析语言包失败: {path}: {error}") from error
    if DEFAULT_LOCALE not in files:
        raise ValueError(f"语言目录缺少默认语言 {DEFAULT_LOCALE}: {directory}")
    return files


def ordered_locales(locales: set[str]) -> list[str]:
    return sorted(locales, key=lambda value: (value != DEFAULT_LOCALE, value))


def required_message_keys(messages: dict[str, object]) -> list[str]:
    """返回不依赖语言集合的必需消息键。"""
    return sorted(key for key in messages if not key.startswith(LANGUAGE_LABEL_PREFIX))


# 占位符覆盖三种生态形态：前端/通用单花括号 {name}、Go 模板 {{.Field}}、printf 动词 %d/%s/%w。
# Go 模板必须先于单花括号剥离，避免 {{.Field}} 被内层规则误判。
# printf 动词后不允许紧跟字母（如 "50%off" 中的 %o），避免把百分号字面量当成占位符。
GO_TEMPLATE_PLACEHOLDER_PATTERN = re.compile(r"\{\{\s*\.[A-Za-z0-9_]+\s*\}\}")
PRINTF_VERB_PATTERN = re.compile(r"%[#0+\- ]*[0-9.]*[bcdoOxXUeEfFgGstvqwp](?![A-Za-z])")
SIMPLE_PLACEHOLDER_PATTERN = re.compile(r"\{[A-Za-z0-9_]+\}")


def message_placeholders(value: object) -> list[str]:
    if isinstance(value, dict):
        value = value.get("other", "")
    if not isinstance(value, str):
        return []
    go_template = GO_TEMPLATE_PLACEHOLDER_PATTERN.findall(value)
    remainder = GO_TEMPLATE_PLACEHOLDER_PATTERN.sub("", value)
    printf = PRINTF_VERB_PATTERN.findall(remainder)
    remainder = PRINTF_VERB_PATTERN.sub("", remainder)
    simple = SIMPLE_PLACEHOLDER_PATTERN.findall(remainder)
    return sorted(go_template + printf + simple)


def validate_locale_sets(file_sets: dict[str, dict[str, Path]]) -> list[str]:
    expected = set(file_sets["backend"])
    for name, files in file_sets.items():
        actual = set(files)
        if actual != expected:
            missing = ", ".join(sorted(expected - actual)) or "无"
            extra = ", ".join(sorted(actual - expected)) or "无"
            raise ValueError(f"{name} 语言集合不一致，缺少: {missing}，多出: {extra}")
    for name, files in file_sets.items():
        reference = json.loads(files[DEFAULT_LOCALE].read_text(encoding="utf-8"))
        reference_keys = required_message_keys(reference)
        for locale, path in files.items():
            messages = json.loads(path.read_text(encoding="utf-8"))
            if required_message_keys(messages) != reference_keys:
                raise ValueError(f"{name}/{locale} 与 {DEFAULT_LOCALE} 的语言键集合不一致")
            for key in reference_keys:
                expected_placeholders = message_placeholders(reference[key])
                actual_placeholders = message_placeholders(messages[key])
                if actual_placeholders != expected_placeholders:
                    raise ValueError(
                        f"{name}/{locale} 文案占位符不一致: {key}，"
                        f"期望 {expected_placeholders}，实际 {actual_placeholders}"
                    )
    backend_messages = {
        locale: json.loads(path.read_text(encoding="utf-8"))
        for locale, path in file_sets["backend"].items()
    }
    codegen_keys = sorted(key for key in backend_messages[DEFAULT_LOCALE] if key.startswith(CODEGEN_MESSAGE_PREFIX))
    if not codegen_keys:
        raise ValueError(f"后端语言目录缺少 {CODEGEN_MESSAGE_PREFIX} 前缀的代码生成文案")
    for locale, messages in backend_messages.items():
        for key, message in messages.items():
            if not isinstance(message, dict) or not isinstance(message.get("other"), str):
                raise ValueError(f"backend/{locale} 的 {key} 必须为包含字符串 other 字段的对象")
        actual_keys = sorted(key for key in messages if key.startswith(CODEGEN_MESSAGE_PREFIX))
        if actual_keys != codegen_keys:
            raise ValueError(f"后端代码生成文案键集合不一致: {locale}")
        for key in codegen_keys:
            if message_placeholders(messages[key]) != message_placeholders(backend_messages[DEFAULT_LOCALE][key]):
                raise ValueError(f"后端代码生成文案占位符不一致: {locale}/{key}")
    common_keys = sorted(key for key in backend_messages[DEFAULT_LOCALE] if key.startswith(COMMON_MESSAGE_PREFIX))
    for locale, messages in backend_messages.items():
        for key in common_keys:
            if message_placeholders(messages[key]) != message_placeholders(backend_messages[DEFAULT_LOCALE][key]):
                raise ValueError(f"后端通用文案占位符不一致: {locale}/{key}")
        admin_messages = json.loads(file_sets["admin-core"][locale].read_text(encoding="utf-8"))
        for key in messages.keys() & admin_messages.keys():
            # OpenAPI 同时合并后端和管理端 Core，同名词条不能因加载顺序改变译文。
            backend_value = messages[key]
            if isinstance(backend_value, dict):
                backend_value = backend_value.get("other")
            if backend_value != admin_messages[key]:
                raise ValueError(f"后端与管理端共享词条内容不一致: {locale}/{key}")
    return ordered_locales(expected)


def identifier(locale: str) -> str:
    value = re.sub(r"[^A-Za-z0-9]", " ", locale).title().replace(" ", "")
    return value or "Locale"


def package_locale_path(locale: str, directory: Path) -> str:
    normalized = locale.lower()
    candidates = [normalized]
    base = normalized.split("-", 1)[0]
    if base != normalized:
        candidates.append(base)
    for candidate in candidates:
        if any((directory / f"{candidate}{extension}").exists() for extension in (".js", ".mjs")):
            return candidate
    raise ValueError(
        f"{directory.name} 缺少 {locale} 的组件语言映射，请安装依赖或补充对应 locale 文件"
    )


def dayjs_locale_path(locale: str) -> str:
    return package_locale_path(locale, DAYJS_LOCALE_DIRECTORY)


def element_locale_path(locale: str) -> str:
    return package_locale_path(locale, ELEMENT_LOCALE_DIRECTORY)


def render_frontend_generated(locales: list[str], include_dayjs: bool, use_double_quotes: bool) -> str:
    quote = '"' if use_double_quotes else "'"
    semicolon = ";" if use_double_quotes else ""

    def js_string(value: str) -> str:
        return f"{quote}{value}{quote}"

    lines = [
        "/* 此文件由 scripts/sync_locales.py 生成，请勿手工修改。 */",
    ]
    if include_dayjs:
        for locale in locales:
            dayjs_path = dayjs_locale_path(locale)
            if dayjs_path:
                lines.append(f'import "dayjs/locale/{dayjs_path}";')
        for locale in locales:
            lines.append(
                f'import elementLocale{identifier(locale)} from "element-plus/es/locale/lang/{element_locale_path(locale)}";'
            )
        lines.append("")
    for locale in locales:
        lines.append(f"import locale{identifier(locale)} from {js_string(f'./{locale}.json')}{semicolon}")
    lines.extend(["", "export const LOCALE_MESSAGES = {"])
    for locale in locales:
        lines.append(f"  {js_string(locale)}: locale{identifier(locale)},")
    lines.extend([
        f"}} as const satisfies Record<string, Record<string, string>>{semicolon}",
        "",
        f"export type GeneratedLocale = keyof typeof LOCALE_MESSAGES{semicolon}",
        f"export const DEFAULT_LOCALE: GeneratedLocale = {js_string(DEFAULT_LOCALE)}{semicolon}",
        f"export const SUPPORTED_LOCALES = Object.keys(LOCALE_MESSAGES) as GeneratedLocale[]{semicolon}",
    ])
    if include_dayjs:
        lines.extend(["", "export const DAYJS_LOCALE_MAP: Record<string, string> = {"])
        for locale in locales:
            dayjs_path = dayjs_locale_path(locale)
            if dayjs_path:
                lines.append(f'  "{locale}": "{dayjs_path}",')
        lines.extend(["};"])
        lines.extend(["", "export const ELEMENT_LOCALES = {"])
        for locale in locales:
            lines.append(f'  "{locale}": elementLocale{identifier(locale)},')
        lines.extend(["} as const;"])
    return "\n".join(lines) + "\n"


def ensure_content(path: Path, content: str, write: bool) -> None:
    current = path.read_text(encoding="utf-8") if path.exists() else ""
    if current == content:
        return
    if not write:
        raise ValueError(f"生成产物过期，请执行同步脚本: {path}")
    path.write_text(content, encoding="utf-8")


def main() -> int:
    parser = argparse.ArgumentParser(description="同步语言包集合和前端注册产物")
    parser.add_argument("--write", action="store_true", help="写入生成产物；默认只检查")
    args = parser.parse_args()

    try:
        file_sets = {name: locale_files(directory) for name, directory in LOCALE_DIRECTORIES.items()}
        locales = validate_locale_sets(file_sets)
        for name, path in FRONTEND_GENERATED_FILES.items():
            ensure_content(path, render_frontend_generated(locales, name == "admin-core", name == "admin-core"), args.write)
    except (OSError, ValueError) as error:
        print(error, file=sys.stderr)
        return 1

    action = "已写入" if args.write else "检查通过"
    print(f"语言包同步{action}：{', '.join(locales)}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
