"""Embedded in icpc-client. Executed as the logged-in desktop user."""
import json
import os
import subprocess
import sys

for line in subprocess.check_output(
    ["systemctl", "--user", "show-environment"], text=True, timeout=5
).splitlines():
    key, _, value = line.partition("=")
    if key in ("DISPLAY", "XAUTHORITY", "WAYLAND_DISPLAY", "XDG_SESSION_TYPE"):
        os.environ[key] = value

import gi
gi.require_version("Gtk", "3.0")
from gi.repository import Gtk, Gdk, GLib, Pango

data = json.load(sys.stdin)
kind = data["kind"]
number = str(data["number"])
title = {
    "edit": "登记设备编号",
    "change": "修改设备编号",
    "show": "设备编号",
    "readonly": "设备编号",
    "notice": "广播通知",
}[kind]
css = Gtk.CssProvider()
css.load_from_data(b"""
window {background: #f3f6fb; color: #15263d;}
label {color: #16263d; font-size: 17px;}
label.header {color: #2157a4; font-weight: bold; font-size: 19px;}
label.temporary {color: #123765; font-weight: bold; font-size: 76px;}
label.digits {color: #123765; font-weight: bold; font-size: 168px;}
label.warning {color: #b03224; font-weight: bold;}
entry {font-size: 32px; padding: 8px;}
button {padding: 8px 24px;}
""")
Gtk.StyleContext.add_provider_for_screen(
    Gdk.Screen.get_default(), css, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION
)
dialog = Gtk.Dialog(title="ICPC · " + title, modal=True)
dialog.set_keep_above(True)
dialog.set_position(Gtk.WindowPosition.CENTER_ALWAYS)
dialog.set_resizable(False)
dialog.set_border_width(20)
box = dialog.get_content_area()
box.set_spacing(16)
box.set_border_width(10)


def label(value, style=None):
    widget = Gtk.Label(label=value)
    if style:
        widget.get_style_context().add_class(style)
    box.pack_start(widget, False, False, 0)
    return widget


label(title, "header")
if kind in ("edit", "change"):
    if kind == "edit":
        label("当前临时编号")
        label(number, "temporary")
        label("请按座位牌输入正式编号（1–8999）")
    else:
        label("当前编号 " + number + "    请输入新编号（1–8999）")
    entry = Gtk.Entry()
    if kind == "change":
        entry.set_text(number)
        entry.select_region(0, -1)
    entry.set_alignment(0.5)
    entry.set_input_purpose(Gtk.InputPurpose.DIGITS)
    entry.set_activates_default(True)
    box.pack_start(entry, False, False, 0)
    warning = label(data["text"], "warning")
    dialog.add_button("取消", Gtk.ResponseType.CANCEL)
    dialog.add_button("确认登记" if kind == "edit" else "保存修改", Gtk.ResponseType.OK)
    dialog.set_default_response(Gtk.ResponseType.OK)
    # Closing, cancelling and minimizing do not complete registration.
    def raise_prompt():
        dialog.deiconify()
        dialog.present()
        return True

    if kind == "edit":
        GLib.timeout_add(1200, raise_prompt)
    while True:
        dialog.show_all()
        entry.grab_focus()
        result = dialog.run()
        value = entry.get_text().strip()
        if result == Gtk.ResponseType.OK:
            if value.isascii() and value.isdigit() and len(value) <= 4 and 1 <= int(value) <= 8999:
                print(int(value), flush=True)
                break
            warning.set_text("请输入 1–8999 之间的编号")
        elif kind == "change":
            break
        else:
            dialog.hide()
            warning.set_text("登记后才能使用，请输入设备编号")
        entry.select_region(0, -1)
else:
    if kind in ("show", "readonly"):
        dialog.set_default_size(600, 360)
        label(number, "digits")
        edit_button = dialog.add_button("修改编号", Gtk.ResponseType.APPLY)
        if kind == "readonly":
            edit_button.set_sensitive(False)
            edit_button.set_tooltip_text("请先在管理页开启手动登记")
    else:
        scroll = Gtk.ScrolledWindow()
        scroll.set_policy(Gtk.PolicyType.NEVER, Gtk.PolicyType.AUTOMATIC)
        scroll.set_size_request(480, 220)
        text = Gtk.Label()
        text.set_text(data["text"])
        text.set_line_wrap(True)
        text.set_line_wrap_mode(Pango.WrapMode.WORD_CHAR)
        text.set_max_width_chars(35)
        text.set_xalign(0)
        text.set_yalign(0)
        scroll.add(text)
        box.pack_start(scroll, True, True, 0)
    dialog.add_button("我知道了" if kind == "notice" else "关闭", Gtk.ResponseType.OK)
    dialog.show_all()
    dialog.present()
    if dialog.run() == Gtk.ResponseType.APPLY and kind == "show":
        print("edit", flush=True)
dialog.destroy()
