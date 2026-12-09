# The Go core (gomobile): its Java side is called from native code by
# name, so R8 must keep it as it is.
-keep class go.** { *; }
-keep class app.nogame.mobile.** { *; }
# The parts the manifest names are kept by R8 already; the widget's
# RemoteViews and the tile are too.
