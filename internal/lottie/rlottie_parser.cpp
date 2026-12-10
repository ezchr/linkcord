// Builds rlottie's JSON parser, and the unzipping of .lottie files it calls.

// An animation may name picture files beside it; rlottie reads them only
// under the folder it is given, which Linkcord never gives. On Windows it
// checks the path with PathCanonicalizeW of shlwapi.dll, a library the
// program would load only for that: shlwapi.h is kept out and the check
// always refuses, so no file is ever read for an animation.
#ifdef _WIN32
#define _INC_SHLWAPI
#define PathCanonicalizeW(out, in) ((void)(out), (void)(in), 0)
#endif

#include "../../third_party/rlottie/src/lottie/lottieparser.cpp"
#include "../../third_party/rlottie/src/lottie/zip/zip.cpp"
