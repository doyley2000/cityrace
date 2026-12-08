package app.cityrace.android.di

import android.content.Context
import app.cityrace.android.BuildConfig
import app.cityrace.android.data.DeviceIdentity
import app.cityrace.android.data.PrefsTokenStore
import app.cityrace.android.flow.AppController
import app.cityrace.api.ApiException
import app.cityrace.api.CityRaceApi
import app.cityrace.api.HttpRequest
import app.cityrace.api.HttpTransport
import app.cityrace.api.OkHttpTransport
import app.cityrace.api.TokenStore
import app.cityrace.location.FusedLocationSource
import app.cityrace.location.LocationSource
import app.cityrace.offline.AssetFetcher
import app.cityrace.offline.SyncEngine
import app.cityrace.offline.SyncTransport
import app.cityrace.offline.room.OfflineStores
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import java.io.IOException
import javax.inject.Singleton

/** The app's one object graph: network, storage, and the flow that drives the screens. */
@Module
@InstallIn(SingletonComponent::class)
object AppModule {
    @Provides
    @Singleton
    fun transport(): HttpTransport = OkHttpTransport()

    @Provides
    @Singleton
    fun tokens(@ApplicationContext context: Context): TokenStore = PrefsTokenStore(context)

    @Provides
    @Singleton
    fun device(@ApplicationContext context: Context): DeviceIdentity = DeviceIdentity(context)

    @Provides
    @Singleton
    fun api(transport: HttpTransport, tokens: TokenStore): CityRaceApi = CityRaceApi(transport, BuildConfig.API_BASE_URL, tokens)

    @Provides
    @Singleton
    fun stores(@ApplicationContext context: Context): OfflineStores = OfflineStores.open(context)

    @Provides
    @Singleton
    fun location(@ApplicationContext context: Context): LocationSource = FusedLocationSource(context)

    /** Assets come from presigned URLs, so they are fetched without the session's token. */
    @Provides
    @Singleton
    fun assets(transport: HttpTransport): AssetFetcher = AssetFetcher { url ->
        val response = transport.send(HttpRequest("GET", url))
        if (response.status != 200) throw IOException("asset download answered ${response.status}")
        response.body
    }

    @Provides
    @Singleton
    fun controller(api: CityRaceApi, stores: OfflineStores, assets: AssetFetcher, device: DeviceIdentity): AppController =
        AppController(api, stores.bundles, assets) { device.info() }

    @Provides
    @Singleton
    fun syncEngine(api: CityRaceApi, stores: OfflineStores, device: DeviceIdentity): SyncEngine {
        val transport =
            SyncTransport { raceId, body ->
                try {
                    api.sync(raceId, body)
                } catch (e: ApiException) {
                    // Server trouble is "try again later" to the sync worker, like no connection.
                    if (e.retryable) throw IOException(e.message, e) else throw e
                }
            }
        return SyncEngine(stores.outbox, stores.breadcrumbs, transport, device.deviceId)
    }
}
