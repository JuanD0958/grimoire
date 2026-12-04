import os,sys,tty,termios,select
fd=sys.stdin.fileno(); tty.setraw(fd)
def q(name,seq):
    os.write(1,seq.encode()); out=b''
    while True:
        r,_,_=select.select([fd],[],[],0.5)
        if not r: break
        out+=os.read(fd,256)
    sys.stdout.write(name+"="+repr(out)+"\r\n")
q("DSR","\x1b[6n"); q("DA1","\x1b[c"); q("DA2","\x1b[>c"); q("DECRQM2026","\x1b[?2026$p"); q("OSC10","\x1b]10;?\x1b\\"); q("OSC11","\x1b]11;?\x1b\\"); q("KITTY","\x1b[?u")
