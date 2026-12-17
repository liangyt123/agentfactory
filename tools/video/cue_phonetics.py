"""Bounded document retrieval key: ICU Mandarin readings, without caption rewrites."""
import ctypes as C
import ctypes.util
from pathlib import Path
from functools import lru_cache
import re
import unicodedata


class HanReadings:
    def __init__(self):
        library=ctypes.util.find_library("icui18n")
        if not library:
            names=sorted(str(x) for x in Path("/usr/lib").glob("*-linux-gnu/libicui18n.so.*")
                         if re.search(r"[.]so[.][0-9]+$",x.name))
            library=names[-1] if names else None
        if not library: raise RuntimeError("ICU Mandarin transliterator unavailable")
        self.dll=C.CDLL(library)
        version=re.search(r"[.]so[.]([0-9]+)",library)
        def api(name):
            return getattr(self.dll,name,None) or getattr(self.dll,f"{name}_{version[1]}")
        self.open=api("utrans_openU")
        self.close=api("utrans_close")
        self.trans=api("utrans_transUChars")
        self.open.argtypes=[C.POINTER(C.c_uint16),C.c_int32,C.c_int,C.c_void_p,C.c_int32,C.c_void_p,C.POINTER(C.c_int32)]
        self.open.restype=C.c_void_p
        self.close.argtypes=[C.c_void_p]
        self.trans.argtypes=[C.c_void_p,C.POINTER(C.c_uint16),C.POINTER(C.c_int32),C.c_int32,C.c_int32,C.POINTER(C.c_int32),C.POINTER(C.c_int32)]
        self.trans.restype=None
        idb="Han-Latin".encode("utf-16-le")
        idbuf=(C.c_uint16*(len(idb)//2)).from_buffer_copy(idb)
        err=C.c_int32()
        self.handle=self.open(idbuf,len(idbuf),0,None,0,None,C.byref(err))
        if not self.handle or err.value>0: raise RuntimeError("cannot open ICU Mandarin transliterator")

    def key(self,text):
        if not isinstance(text,str) or len(text)>256: raise ValueError("phonetic text is not bounded")
        raw=text.encode("utf-16-le")
        buf=(C.c_uint16*4096)()
        C.memmove(buf,raw,len(raw))
        n=C.c_int32(len(raw)//2); lim=C.c_int32(n.value); err=C.c_int32()
        self.trans(self.handle,buf,C.byref(n),len(buf),0,C.byref(lim),C.byref(err))
        if err.value>0 or not 0<=n.value<len(buf): raise RuntimeError("Mandarin transliteration failed")
        result=C.string_at(buf,n.value*2).decode("utf-16-le")
        return re.sub(r"[^a-z0-9]","",unicodedata.normalize("NFD",result).lower())


@lru_cache(maxsize=1)
def reader():
    return HanReadings()


@lru_cache(maxsize=256)
def reading_key(text):
    return reader().key(text)


def keys_match(term, readings):
    if not re.fullmatch(r"[\u4e00-\u9fff]{2,32}",term):return False
    k=reading_key(term)
    return bool(k) and len(readings)==2 and all(k in reading_key(t) for t in readings)


def verified_caption_term(text, term, readings):
    """Replace a unique homophonic span with a verified catalog term.

    Only bookkeeping for a displayed subtitle, not verbatim certification.
    Never touches amounts, dates or text outside the matched span.
    """
    if term in text or not keys_match(term,readings):return text
    chars=[(pos,c) for pos,c in enumerate(text) if "\u4e00"<=c<="\u9fff"]
    target=reading_key(term)
    matches=[]
    for i in range(len(chars)-len(term)+1):
        j=i+len(term)-1
        lo,hi=chars[i][0],chars[j][0]+1
        if not re.fullmatch(r"[\u4e00-\u9fff，、, ]+",text[lo:hi]):continue
        if reading_key(text[lo:hi])==target:matches.append((lo,hi))
    if len(matches)!=1:return text
    lo,hi=matches[0]
    return text[:lo]+term+text[hi:]
