# Keep WebView @JavascriptInterface methods and bridge class
-keepclassmembers class * {
    @android.webkit.JavascriptInterface <methods>;
}
-keep class com.myreader.app.reader.ReaderJsBridge { *; }

# Keep Application & WorkManager workers
-keep class com.myreader.app.MyReaderApplication { *; }
-keep class com.myreader.app.sync.SyncWorker {
    public <init>(android.content.Context, androidx.work.WorkerParameters);
}

# Keep Room generated implementations and entities
-keep class * extends androidx.room.RoomDatabase
-keep class * extends androidx.room.RoomDatabase_Impl
-keep class com.myreader.app.data.db.** { *; }

# Keep kotlinx.serialization serializers & @Serializable models
-keepattributes *Annotation*,InnerClasses
-dontnote kotlinx.serialization.AnnotationsKt
-keepclassmembers class kotlinx.serialization.json.** {
    *** Companion;
}
-keepclasseswithmembers class kotlinx.serialization.json.** {
    kotlinx.serialization.KSerializer serializer(...);
}
-keep,includedescriptorclasses class com.myreader.app.**$$serializer { *; }
-keepclassmembers class com.myreader.app.** {
    *** Companion;
}
-keepclasseswithmembers class com.myreader.app.** {
    kotlinx.serialization.KSerializer serializer(...);
}
-keep @kotlinx.serialization.Serializable class com.myreader.app.** { *; }
-keep class com.myreader.app.library.CatalogFileDto { *; }
-keep class com.myreader.app.library.CatalogBookDto { *; }
