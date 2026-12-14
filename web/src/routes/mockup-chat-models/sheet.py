import sys
from PIL import Image, ImageDraw, ImageFont
src = '/tmp/shots'
out = '/mnt/project-files/chat-models'
try:
    font = ImageFont.truetype('/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf', 34)
    small = ImageFont.truetype('/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf', 24)
except OSError:
    font = small = ImageFont.load_default()

def sheet(name, title, rows, width_desktop=1100, width_phone=420):
    tiles = []
    for row in rows:
        ims = []
        for f, cap in row:
            im = Image.open(f'{src}/{f}.png').convert('RGB')
            w = width_phone if 'phone' in f else width_desktop
            im = im.resize((w, int(im.height * w / im.width)), Image.LANCZOS)
            ims.append((im, cap))
        tiles.append(ims)
    pad = 30
    rw = [sum(i.width for i, _ in r) + pad * (len(r) + 1) for r in tiles]
    rh = [max(i.height for i, _ in r) + 50 for r in tiles]
    W = max(rw); H = 90 + sum(rh) + pad * len(tiles)
    s = Image.new('RGB', (W, H), (236, 233, 228))
    d = ImageDraw.Draw(s)
    d.text((pad, 28), title, fill=(30, 25, 30), font=font)
    y = 90
    for r, h in zip(tiles, rh):
        x = pad
        for im, cap in r:
            d.text((x, y), cap, fill=(70, 65, 70), font=small)
            s.paste(im, (x, y + 40))
            x += im.width + pad
        y += h + pad
    s.save(f'{out}/{name}.png')
    print(name, s.size)

sheet('sheet-admin-a', 'Admin A (recommended): one list of chat models on the Chat job', [
    [('admin-a-desktop-dark', 'Desktop, Twilight (Add a model open)'), ('admin-a-desktop-light', 'Desktop, Linen'),
     ('admin-a-phone-dark', 'Phone, Twilight'), ('admin-a-phone-light', 'Phone, Linen')]])
sheet('sheet-admin-b', 'Admin B: switch models on under each provider, default on the Chat job', [
    [('admin-b-desktop-light', 'Desktop, Linen'), ('admin-b-desktop-dark', 'Desktop, Twilight'),
     ('admin-b-phone-light', 'Phone, Linen'), ('admin-b-phone-dark', 'Phone, Twilight')]])
sheet('sheet-chat-a', 'Chat A (recommended): model name inside the box, beside Send', [
    [('chat-a-welcome-desktop-light', 'New chat, Linen'), ('chat-a-menu-desktop-dark', 'Menu open, Twilight')],
    [('chat-a-convo-desktop-dark', 'After switching mid-chat, Twilight'), ('chat-a-convomenu-desktop-light', 'Menu open in a chat, Linen')],
    [('chat-a-welcome-phone-dark', 'Phone, new chat'), ('chat-a-menu-phone-light', 'Phone, menu'),
     ('chat-a-convo-phone-light', 'Phone, in a chat'), ('chat-a-convomenu-phone-dark', 'Phone, menu in a chat')]],
    width_desktop=1000)
sheet('sheet-chat-b', 'Chat B: model under the box, on the right', [
    [('chat-b-welcome-desktop-light', 'New chat, Linen'), ('chat-b-menu-desktop-dark', 'Menu open, Twilight')],
    [('chat-b-convo-desktop-dark', 'After switching mid-chat, Twilight'), ('chat-b-convomenu-desktop-light', 'Menu open in a chat, Linen')],
    [('chat-b-welcome-phone-dark', 'Phone, new chat'), ('chat-b-menu-phone-light', 'Phone, menu'),
     ('chat-b-convo-phone-light', 'Phone, in a chat'), ('chat-b-convomenu-phone-dark', 'Phone, menu in a chat')]],
    width_desktop=1000)
