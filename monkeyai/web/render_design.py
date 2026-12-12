"""把同目录 DESIGN.md 的公开变量与原文同步到已有的离线样张。"""
from html import escape
from pathlib import Path
import re


def swatches(css):
    groups = {}
    for line in css.split('}', 1)[0].splitlines():
        group = re.fullmatch(r'\s*/\* (.+?) \*/', line)
        if group:
            cards = groups.setdefault(group[1], [])
            continue
        token = re.fullmatch(r'\s*--([\w-]+): [^;]+; /\* (.+?)：(.+?) \*/', line)
        if not token:
            if line.strip().startswith('--'):
                raise ValueError('每个公开颜色需要名称和用途：' + line)
            continue
        key, label, usage = map(escape, token.groups())
        cards.append(f'<button type="button" class="color" data-color="{key}" '
                     f'style="background:var(--{key})" title="{usage} 点击复制变量名。">'
                     f'<b>{label}</b><code>--{key}</code><small data-token="{key}"></small></button>')
    parts = []
    for i, (name, cards) in enumerate(groups.items()):
        body = '<div class="colors">' + '\n'.join(cards) + '</div>'
        if i < 2:
            parts.append(f'<div class="palette-group"><h3>{escape(name)}</h3>{body}</div>')
        else:
            parts.append(f'<details class="palette-group"><summary>{escape(name)}（{len(cards)}）</summary>{body}</details>')
    return '\n'.join(parts)


def radii(css):
    return '\n'.join(f'<figure><i aria-hidden="true" style="border-radius:var(--{key})"></i>'
                     f'<figcaption><b><span data-radius></span> · {escape(use)}</b><code>--{key}</code></figcaption></figure>'
                     for key, use in re.findall(r'--(radius-[\w-]+): [^;]+; /\* (.+?) \*/', css))


def render(md, html):
    blocks = re.findall(r'^~~~css\n(.*?)^~~~', md.replace(chr(96)*3, '~~~'), re.M | re.S)
    if not blocks or '</style' in ''.join(blocks).lower():
        raise ValueError('缺少有效 CSS 块')
    sections = {'theme': '\n'.join(blocks), 'palette': swatches(blocks[0]),
                'radii': radii('\n'.join(blocks)), 'source': escape(md)}
    for key, content in sections.items():
        start, end = ((f'/* {key}:start */', f'/* {key}:end */') if key == 'theme'
                      else (f'<!-- {key}:start -->', f'<!-- {key}:end -->'))
        if html.count(start) != 1 or html.count(end) != 1:
            raise ValueError('预览模板缺少唯一的同步标记：' + key)
        if key == 'source':
            content = '<pre id="source" tabindex="0">' + content + '</pre>'
        a = html.index(start) + len(start)
        html = html[:a] + '\n' + content + '\n' + html[html.index(end, a):]
    return html


if __name__ == '__main__':
    root = Path(__file__).resolve().parent
    page = root / 'design.html'
    doc = (root / 'DESIGN.md').read_text(encoding='utf-8')
    result = render(doc, page.read_text(encoding='utf-8'))
    page.write_text(result, encoding='utf-8')
    print('已从 DESIGN.md 同步 design.html。')
